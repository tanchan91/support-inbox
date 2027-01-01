package inbox

import (
	"errors"
	"net/http"

	"support-inbox/backend/internal/auth"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/ticket"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Reply must be wrapped by auth RequireUser.
func (h *Handler) Reply(w http.ResponseWriter, r *http.Request) {
	id, err := ticket.PathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var in ReplyInput
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	user := auth.UserFrom(r.Context())
	msg, created, err := h.service.Reply(r.Context(), id, Author{ID: user.ID, Name: user.Name}, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, map[string]conversation.Message{"message": msg})
}

// Retry must be wrapped by auth RequireUser.
func (h *Handler) Retry(w http.ResponseWriter, r *http.Request) {
	id, err := ticket.PathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	msg, err := h.service.Retry(r.Context(), id, r.PathValue("messageId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]conversation.Message{"message": msg})
}

func (h *Handler) ListMessages(w http.ResponseWriter, r *http.Request) {
	id, err := ticket.PathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	messages, err := h.service.ListMessages(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string][]conversation.Message{"messages": messages})
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid inbound.ValidationError
	if errors.As(err, &invalid) {
		httpx.WriteError(w, r, httpx.Invalid("Dữ liệu không hợp lệ", invalid))
		return
	}
	switch {
	case errors.Is(err, conversation.ErrNotFound):
		httpx.WriteError(w, r, httpx.NotFound("Không tìm thấy tin nhắn"))
	case errors.Is(err, conversation.ErrNotRetryable):
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusConflict, Code: "not_retryable", Message: "Chỉ gửi lại được tin đã gửi lỗi"})
	default:
		httpx.WriteError(w, r, ticket.HTTPError(err))
	}
}
