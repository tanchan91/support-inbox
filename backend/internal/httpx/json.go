// Package httpx holds the shared HTTP utilities: JSON, errors and middleware.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
)

const maxBodyBytes = 64 << 10

// Error is the error returned to the client, in the format defined in docs/api.md.
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Invalid creates a 400 error; fields may be nil.
func Invalid(message string, fields map[string]string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: message, Fields: fields}
}

func Unauthorized() *Error {
	return &Error{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "Bạn chưa đăng nhập hoặc phiên đã hết hạn"}
}

func Unavailable(message string) *Error {
	return &Error{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: message}
}

func NotFound(message string) *Error {
	return &Error{Status: http.StatusNotFound, Code: "not_found", Message: message}
}

// Decode reads exactly one JSON value from the body into dst.
func Decode(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return decodeError(err)
	}
	// The decoder stops after the first value, so check that nothing follows it.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return decodeError(err)
	}
	return nil
}

func decodeError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &Error{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "Nội dung gửi lên vượt quá 64 KiB"}
	}
	return Invalid("JSON không hợp lệ", nil)
}

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// The header is already sent, so nothing more can be done about a write error (the
	// client disconnected).
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError sends an error to the client. An error that is not an *Error is logged and
// its details are hidden.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		slog.ErrorContext(r.Context(), "request failed", "request_id", RequestID(r.Context()), "error", err)
		e = &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Có lỗi xảy ra, vui lòng thử lại"}
	}
	JSON(w, e.Status, map[string]*Error{"error": e})
}
