package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"

	"go-microservice/services"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newUserRouter(service *services.UserService) *mux.Router {
	router := mux.NewRouter()
	api := router.PathPrefix("/api").Subrouter()
	NewUserHandler(service, testLogger()).Register(api)
	return router
}

func performRequest(router http.Handler, method, path, body, contentType string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

func decodeMap(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
	}
	return payload
}

func TestUserHandlerCRUD(t *testing.T) {
	service := services.NewUserService(nil, nil)
	router := newUserRouter(service)

	recorder := performRequest(router, http.MethodPost, "/api/users",
		`{"name":" Alice ","email":"Alice@Example.com"}`, "application/json")
	if recorder.Code != http.StatusCreated {
		t.Fatalf("POST status = %d, want %d; body=%s", recorder.Code, http.StatusCreated, recorder.Body.String())
	}
	if got := recorder.Header().Get("Location"); got != "/api/users/1" {
		t.Errorf("Location = %q, want /api/users/1", got)
	}
	created := decodeMap(t, recorder)
	if created["id"].(float64) != 1 || created["email"] != "alice@example.com" {
		t.Errorf("POST body = %+v, want normalized user with id 1", created)
	}

	recorder = performRequest(router, http.MethodGet, "/api/users", "", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET list status = %d, want 200", recorder.Code)
	}
	var list []map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("GET list length = %d, want 1", len(list))
	}

	recorder = performRequest(router, http.MethodGet, "/api/users/1", "", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", recorder.Code)
	}

	recorder = performRequest(router, http.MethodPut, "/api/users/1",
		`{"name":"Bob","email":"bob@example.com"}`, "application/json")
	if recorder.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
	}
	updated := decodeMap(t, recorder)
	if updated["name"] != "Bob" || updated["email"] != "bob@example.com" {
		t.Errorf("PUT body = %+v, want updated user", updated)
	}

	recorder = performRequest(router, http.MethodDelete, "/api/users/1", "", "")
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("DELETE status = %d, want 204", recorder.Code)
	}
	if recorder.Body.Len() != 0 {
		t.Errorf("DELETE body = %q, want empty", recorder.Body.String())
	}

	recorder = performRequest(router, http.MethodGet, "/api/users/1", "", "")
	if recorder.Code != http.StatusNotFound {
		t.Errorf("GET deleted user status = %d, want 404", recorder.Code)
	}
}

func TestUserHandlerValidationAndDecoding(t *testing.T) {
	service := services.NewUserService(nil, nil)
	router := newUserRouter(service)

	tests := []struct {
		name        string
		method      string
		path        string
		body        string
		contentType string
		wantStatus  int
		wantCode    string
	}{
		{
			name: "invalid email", method: http.MethodPost, path: "/api/users",
			body: `{"name":"Alice","email":"not-an-email"}`, contentType: "application/json",
			wantStatus: http.StatusBadRequest, wantCode: "validation_error",
		},
		{
			name: "empty name", method: http.MethodPost, path: "/api/users",
			body: `{"name":"","email":"a@example.com"}`, contentType: "application/json",
			wantStatus: http.StatusBadRequest, wantCode: "validation_error",
		},
		{
			name: "malformed json", method: http.MethodPost, path: "/api/users",
			body: `{"name":`, contentType: "application/json",
			wantStatus: http.StatusBadRequest, wantCode: "invalid_json",
		},
		{
			name: "trailing json", method: http.MethodPost, path: "/api/users",
			body: `{"name":"A","email":"a@example.com"}{"x":1}`, contentType: "application/json",
			wantStatus: http.StatusBadRequest, wantCode: "invalid_json",
		},
		{
			name: "empty body", method: http.MethodPost, path: "/api/users",
			body: "", contentType: "application/json",
			wantStatus: http.StatusBadRequest, wantCode: "empty_body",
		},
		{
			name: "wrong content type", method: http.MethodPost, path: "/api/users",
			body: `{"name":"A","email":"a@example.com"}`, contentType: "text/plain",
			wantStatus: http.StatusUnsupportedMediaType, wantCode: "unsupported_media_type",
		},
		{
			name: "invalid id", method: http.MethodGet, path: "/api/users/abc",
			wantStatus: http.StatusBadRequest, wantCode: "invalid_id",
		},
		{
			name: "missing user", method: http.MethodGet, path: "/api/users/999",
			wantStatus: http.StatusNotFound, wantCode: "not_found",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			recorder := performRequest(router, tc.method, tc.path, tc.body, tc.contentType)
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", recorder.Code, tc.wantStatus, recorder.Body.String())
			}
			var payload struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode error response: %v", err)
			}
			if payload.Error.Code != tc.wantCode {
				t.Errorf("error code = %q, want %q", payload.Error.Code, tc.wantCode)
			}
		})
	}
}

func TestUserHandlerDuplicateEmail(t *testing.T) {
	service := services.NewUserService(nil, nil)
	router := newUserRouter(service)

	first := performRequest(router, http.MethodPost, "/api/users",
		`{"name":"Alice","email":"alice@example.com"}`, "application/json")
	if first.Code != http.StatusCreated {
		t.Fatalf("first POST status = %d", first.Code)
	}

	second := performRequest(router, http.MethodPost, "/api/users",
		`{"name":"Other","email":"ALICE@example.com"}`, "application/json")
	if second.Code != http.StatusConflict {
		t.Fatalf("duplicate POST status = %d, want 409; body=%s", second.Code, second.Body.String())
	}
}

func TestUserHandlerMethodNotAllowed(t *testing.T) {
	router := newUserRouter(services.NewUserService(nil, nil))
	recorder := performRequest(router, http.MethodPatch, "/api/users/1", "", "")
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Errorf("PATCH status = %d, want 405", recorder.Code)
	}
}

func TestUserHandlerPanicRecovered(t *testing.T) {
	router := mux.NewRouter()
	router.Use(panicMiddleware)
	router.HandleFunc("/panic", func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})

	recorder := performRequest(router, http.MethodGet, "/panic", "", "")
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "internal_error") {
		t.Errorf("body = %q, want JSON error", recorder.Body.String())
	}
}

func panicMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":{"code":"internal_error","message":"internal server error"}}`))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func TestIntegrationHandlerAvatarFlow(t *testing.T) {
	store := &fakeAvatarStore{
		enabled:   true,
		uploadKey: "avatars/1",
		getURL:    "http://minio/presigned",
	}
	router := newIntegrationRouter(store, fakeUsers{1: true})

	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRfake-png-data")
	body, contentType := multipartBody(t, "file", "avatar.png", png)

	req := httptest.NewRequest(http.MethodPost, "/api/users/1/avatar", body)
	req.Header.Set("Content-Type", contentType)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, want 201; body=%s", recorder.Code, recorder.Body.String())
	}
	if store.uploadedContentType != "image/png" {
		t.Errorf("content type = %q, want image/png", store.uploadedContentType)
	}
	if store.uploadedSize != int64(len(png)) {
		t.Errorf("size = %d, want %d", store.uploadedSize, len(png))
	}
	if !bytes.Equal(store.uploadedData, png) {
		t.Errorf("stored data = %q, want %q", store.uploadedData, png)
	}

	recorder = performRequest(router, http.MethodGet, "/api/users/1/avatar", "", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("get status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
	}
	payload := decodeMap(t, recorder)
	if payload["url"] != store.getURL {
		t.Errorf("url = %v, want %s", payload["url"], store.getURL)
	}

	recorder = performRequest(router, http.MethodGet, "/api/users/1/avatar?redirect=true", "", "")
	if recorder.Code != http.StatusTemporaryRedirect {
		t.Fatalf("redirect status = %d, want 307", recorder.Code)
	}
	if location := recorder.Header().Get("Location"); location != store.getURL {
		t.Errorf("Location = %q, want %q", location, store.getURL)
	}

	recorder = performRequest(router, http.MethodDelete, "/api/users/1/avatar", "", "")
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", recorder.Code)
	}
	if !store.deleted {
		t.Error("store.Delete() was not called")
	}
}

func TestIntegrationHandlerErrors(t *testing.T) {
	t.Run("storage disabled", func(t *testing.T) {
		store := &fakeAvatarStore{enabled: false}
		router := newIntegrationRouter(store, fakeUsers{1: true})
		recorder := performRequest(router, http.MethodGet, "/api/users/1/avatar", "", "")
		if recorder.Code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want 503", recorder.Code)
		}
	})

	t.Run("user not found", func(t *testing.T) {
		store := &fakeAvatarStore{enabled: true}
		router := newIntegrationRouter(store, fakeUsers{})
		recorder := performRequest(router, http.MethodGet, "/api/users/1/avatar", "", "")
		if recorder.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", recorder.Code)
		}
	})

	t.Run("unsupported image", func(t *testing.T) {
		store := &fakeAvatarStore{enabled: true}
		router := newIntegrationRouter(store, fakeUsers{1: true})
		body, contentType := multipartBody(t, "file", "note.txt", []byte("plain text, not an image"))
		req := httptest.NewRequest(http.MethodPost, "/api/users/1/avatar", body)
		req.Header.Set("Content-Type", contentType)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusUnsupportedMediaType {
			t.Errorf("status = %d, want 415; body=%s", recorder.Code, recorder.Body.String())
		}
	})

	t.Run("storage failure", func(t *testing.T) {
		store := &fakeAvatarStore{enabled: true, getErr: errors.New("minio down")}
		router := newIntegrationRouter(store, fakeUsers{1: true})
		recorder := performRequest(router, http.MethodGet, "/api/users/1/avatar", "", "")
		if recorder.Code != http.StatusBadGateway {
			t.Errorf("status = %d, want 502", recorder.Code)
		}
	})
}

func TestHealthAndReadiness(t *testing.T) {
	recorder := httptest.NewRecorder()
	Health(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK {
		t.Errorf("Health status = %d, want 200", recorder.Code)
	}

	ready := httptest.NewRecorder()
	Ready(fakeReadiness{ready: true, enabled: true})(ready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ready.Code != http.StatusOK {
		t.Errorf("Ready status = %d, want 200", ready.Code)
	}

	notReady := httptest.NewRecorder()
	Ready(fakeReadiness{ready: false, enabled: true})(notReady, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if notReady.Code != http.StatusServiceUnavailable {
		t.Errorf("Ready status = %d, want 503", notReady.Code)
	}
}

func newIntegrationRouter(store AvatarStore, users UserExister) *mux.Router {
	router := mux.NewRouter()
	api := router.PathPrefix("/api").Subrouter()
	NewIntegrationHandler(store, users, testLogger()).Register(api)
	return router
}

func multipartBody(t *testing.T, field, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile(field, filename)
	if err != nil {
		t.Fatalf("CreateFormFile() error = %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write multipart content: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	return body, writer.FormDataContentType()
}

type fakeUsers map[int]bool

func (f fakeUsers) Exists(id int) bool {
	return f[id]
}

type fakeReadiness struct {
	ready   bool
	enabled bool
}

func (f fakeReadiness) Ready() bool   { return f.ready }
func (f fakeReadiness) Enabled() bool { return f.enabled }

type fakeAvatarStore struct {
	enabled             bool
	uploadKey           string
	uploadErr           error
	getURL              string
	getErr              error
	deleteErr           error
	uploadedContentType string
	uploadedSize        int64
	uploadedData        []byte
	deleted             bool
}

func (f *fakeAvatarStore) Enabled() bool { return f.enabled }

func (f *fakeAvatarStore) Upload(_ context.Context, _ int, contentType string, reader io.Reader, size int64) (string, error) {
	if f.uploadErr != nil {
		return "", f.uploadErr
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}
	f.uploadedContentType = contentType
	f.uploadedSize = size
	f.uploadedData = data
	return f.uploadKey, nil
}

func (f *fakeAvatarStore) PresignedGetURL(_ context.Context, _ int, _ time.Duration) (string, error) {
	if f.getErr != nil {
		return "", f.getErr
	}
	return f.getURL, nil
}

func (f *fakeAvatarStore) Delete(_ context.Context, _ int) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = true
	return nil
}
