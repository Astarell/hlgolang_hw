package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"

	"go-microservice/models"
	"go-microservice/services"
	"go-microservice/utils"
)

type UserHandler struct {
	service *services.UserService
	logger  *slog.Logger
}

func NewUserHandler(service *services.UserService, logger *slog.Logger) *UserHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &UserHandler{service: service, logger: logger}
}

func (h *UserHandler) Register(router *mux.Router) {
	router.HandleFunc("/users", h.List).Methods(http.MethodGet)
	router.HandleFunc("/users", h.Create).Methods(http.MethodPost)
	router.HandleFunc("/users/{id}", h.Get).Methods(http.MethodGet)
	router.HandleFunc("/users/{id}", h.Update).Methods(http.MethodPut)
	router.HandleFunc("/users/{id}", h.Delete).Methods(http.MethodDelete)
}

func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	users := h.service.List()
	writeJSON(w, http.StatusOK, users)
}

func (h *UserHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := userIDFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}

	user, ok := h.service.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) {
	var input models.UserInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeDecodeError(w, err)
		return
	}

	user, err := h.service.Create(r.Context(), input)
	if err != nil {
		h.writeServiceError(w, r.Context(), err)
		return
	}

	w.Header().Set("Location", "/api/users/"+strconv.Itoa(user.ID))
	writeJSON(w, http.StatusCreated, user)
}

func (h *UserHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := userIDFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}

	var input models.UserInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeDecodeError(w, err)
		return
	}

	user, err := h.service.Update(r.Context(), id, input)
	if err != nil {
		h.writeServiceError(w, r.Context(), err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *UserHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := userIDFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}

	if err := h.service.Delete(r.Context(), id); err != nil {
		h.writeServiceError(w, r.Context(), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *UserHandler) writeServiceError(w http.ResponseWriter, ctx context.Context, err error) {
	var validation *models.ValidationError
	switch {
	case errors.As(err, &validation):
		writeValidationError(w, validation)
	case errors.Is(err, services.ErrUserNotFound):
		writeError(w, http.StatusNotFound, "not_found", "user not found")
	case errors.Is(err, services.ErrEmailConflict):
		writeError(w, http.StatusConflict, "email_conflict", "a user with this email already exists")
	default:
		h.logger.Error("user operation failed",
			"error", err,
			"request_id", utils.RequestIDFromContext(ctx),
		)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}
