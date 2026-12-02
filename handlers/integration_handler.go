package handlers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"

	"go-microservice/services"
	"go-microservice/utils"
)

const MaxAvatarSize int64 = 5 << 20

const avatarPresignTTL = 15 * time.Minute

var allowedAvatarTypes = map[string]struct{}{
	"image/jpeg": {},
	"image/png":  {},
	"image/gif":  {},
	"image/webp": {},
}

type AvatarStore interface {
	Enabled() bool
	Upload(ctx context.Context, userID int, contentType string, reader io.Reader, size int64) (string, error)
	PresignedGetURL(ctx context.Context, userID int, expiry time.Duration) (string, error)
	Delete(ctx context.Context, userID int) error
}

type UserExister interface {
	Exists(id int) bool
}

type IntegrationHandler struct {
	store  AvatarStore
	users  UserExister
	logger *slog.Logger
}

func NewIntegrationHandler(store AvatarStore, users UserExister, logger *slog.Logger) *IntegrationHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &IntegrationHandler{store: store, users: users, logger: logger}
}

func (h *IntegrationHandler) Register(router *mux.Router) {
	router.HandleFunc("/users/{id}/avatar", h.UploadAvatar).Methods(http.MethodPost, http.MethodPut)
	router.HandleFunc("/users/{id}/avatar", h.GetAvatar).Methods(http.MethodGet)
	router.HandleFunc("/users/{id}/avatar", h.DeleteAvatar).Methods(http.MethodDelete)
}

func (h *IntegrationHandler) UploadAvatar(w http.ResponseWriter, r *http.Request) {
	id, err := userIDFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	if !h.store.Enabled() {
		writeError(w, http.StatusServiceUnavailable, "storage_disabled", "object storage integration is disabled")
		return
	}
	if !h.users.Exists(id) {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxAvatarSize+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "avatar must not exceed 5 MiB")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_multipart", "request must be multipart/form-data with a file field")
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", `multipart field "file" is required`)
		return
	}
	defer func() { _ = file.Close() }()

	if header.Size <= 0 {
		writeError(w, http.StatusBadRequest, "empty_file", "uploaded file is empty")
		return
	}
	if header.Size > MaxAvatarSize {
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "avatar must not exceed 5 MiB")
		return
	}

	head := make([]byte, 512)
	n, readErr := io.ReadFull(file, head)
	if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_file", "could not read uploaded file")
		return
	}
	if n == 0 {
		writeError(w, http.StatusBadRequest, "empty_file", "uploaded file is empty")
		return
	}

	contentType := http.DetectContentType(head[:n])
	if _, allowed := allowedAvatarTypes[contentType]; !allowed {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "avatar must be a JPEG, PNG, GIF or WebP image")
		return
	}

	reader := io.MultiReader(bytes.NewReader(head[:n]), file)
	key, err := h.store.Upload(r.Context(), id, contentType, reader, header.Size)
	if err != nil {
		h.writeStoreError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"object_key":   key,
		"content_type": contentType,
		"size":         header.Size,
	})
}

func (h *IntegrationHandler) GetAvatar(w http.ResponseWriter, r *http.Request) {
	id, err := userIDFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	if !h.store.Enabled() {
		writeError(w, http.StatusServiceUnavailable, "storage_disabled", "object storage integration is disabled")
		return
	}
	if !h.users.Exists(id) {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}

	url, err := h.store.PresignedGetURL(r.Context(), id, avatarPresignTTL)
	if err != nil {
		h.writeStoreError(w, r, err)
		return
	}

	if redirect := r.URL.Query().Get("redirect"); redirect == "1" || redirect == "true" {
		http.Redirect(w, r, url, http.StatusTemporaryRedirect)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"url":                url,
		"expires_in_seconds": int(avatarPresignTTL.Seconds()),
		"object_key":         "avatars/" + strconv.Itoa(id),
	})
}

func (h *IntegrationHandler) DeleteAvatar(w http.ResponseWriter, r *http.Request) {
	id, err := userIDFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	if !h.store.Enabled() {
		writeError(w, http.StatusServiceUnavailable, "storage_disabled", "object storage integration is disabled")
		return
	}
	if !h.users.Exists(id) {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}

	if err := h.store.Delete(r.Context(), id); err != nil {
		h.writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *IntegrationHandler) writeStoreError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, services.ErrStorageDisabled):
		writeError(w, http.StatusServiceUnavailable, "storage_disabled", "object storage integration is disabled")
	case errors.Is(err, services.ErrAvatarNotFound):
		writeError(w, http.StatusNotFound, "avatar_not_found", "avatar not found")
	default:
		h.logger.Error("object storage operation failed",
			"error", err,
			"request_id", utils.RequestIDFromContext(r.Context()),
		)
		writeError(w, http.StatusBadGateway, "storage_unavailable", "object storage is temporarily unavailable")
	}
}
