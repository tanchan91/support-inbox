// Package httpx chứa các tiện ích HTTP dùng chung: JSON, lỗi và middleware.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
)

const maxBodyBytes = 64 << 10

// Error là lỗi trả về cho client, đúng khuôn trong docs/api.md.
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Invalid tạo lỗi 400; fields có thể nil.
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

// Decode đọc đúng một giá trị JSON từ body vào dst.
func Decode(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return decodeError(err)
	}
	// Decoder dừng sau giá trị đầu tiên, nên phải kiểm tra không còn gì phía sau.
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
	// Header đã gửi đi nên lỗi ghi (client ngắt kết nối) không xử lý gì thêm được.
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError trả lỗi cho client. Lỗi không phải *Error được ghi log và giấu chi tiết.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		slog.ErrorContext(r.Context(), "request failed", "request_id", RequestID(r.Context()), "error", err)
		e = &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Có lỗi xảy ra, vui lòng thử lại"}
	}
	JSON(w, e.Status, map[string]*Error{"error": e})
}
