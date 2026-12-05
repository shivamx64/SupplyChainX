package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/auth"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/repository"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/scan"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/storage"
)

const maxRequestBodyBytes = 1 << 20

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(value)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{
		Code:      code,
		Message:   message,
		RequestID: requestIDFrom(r.Context()),
	}})
}

func writeDomainError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidInput),
		errors.Is(err, scan.ErrInvalidInput),
		errors.Is(err, repository.ErrInvalidURL):
		writeError(w, r, http.StatusBadRequest, "invalid_input", err.Error())
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, r, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
	case errors.Is(err, auth.ErrEmailTaken):
		writeError(w, r, http.StatusConflict, "email_taken", "an account with this email already exists")
	case errors.Is(err, auth.ErrRateLimited):
		writeError(w, r, http.StatusTooManyRequests, "rate_limited", "too many requests; try again later")
	case errors.Is(err, auth.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "this action is not permitted")
	case errors.Is(err, repository.ErrDuplicate):
		writeError(w, r, http.StatusConflict, "repository_exists", "this repository is already registered")
	case errors.Is(err, repository.ErrNotFound), errors.Is(err, scan.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "resource not found")
	case errors.Is(err, repository.ErrActiveScan):
		writeError(w, r, http.StatusConflict, "active_scans", "the repository has pending or running scans")
	case errors.Is(err, scan.ErrInvalidState):
		writeError(w, r, http.StatusConflict, "invalid_state", "the scan is already in a terminal state")
	case errors.Is(err, storage.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "artifact not found")
	case errors.Is(err, storage.ErrTooLarge):
		writeError(w, r, http.StatusRequestEntityTooLarge, "too_large", "artifact exceeds the size limit")
	case errors.Is(err, database.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "resource not found")
	default:
		logger.ErrorContext(r.Context(), "unhandled request error",
			"error", err,
			"method", r.Method,
			"path", r.URL.Path,
		)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "an internal error occurred")
	}
}

// decodeJSON enforces a JSON content type, a body limit, and strict field
// matching. It rejects trailing data and empty bodies.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.EqualFold(mediaType, "application/json") {
		return &httpError{status: http.StatusUnsupportedMediaType, code: "unsupported_media_type", message: "Content-Type must be application/json"}
	}
	body := http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return decodeError(err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return &httpError{status: http.StatusBadRequest, code: "invalid_json", message: "request body must contain exactly one JSON object"}
	}
	return nil
}

func decodeError(err error) error {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return &httpError{status: http.StatusRequestEntityTooLarge, code: "request_too_large", message: fmt.Sprintf("request body must be at most %d bytes", maxRequestBodyBytes)}
	}
	if errors.Is(err, io.EOF) {
		return &httpError{status: http.StatusBadRequest, code: "empty_body", message: "request body is required"}
	}
	return &httpError{status: http.StatusBadRequest, code: "invalid_json", message: "request body is not valid JSON"}
}

type httpError struct {
	status  int
	code    string
	message string
}

func (e *httpError) Error() string { return e.message }

func writeHTTPError(w http.ResponseWriter, r *http.Request, err error) bool {
	var he *httpError
	if errors.As(err, &he) {
		writeError(w, r, he.status, he.code, he.message)
		return true
	}
	return false
}
