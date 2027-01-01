package ticket

import (
	"errors"
	"net/http"
	"strconv"

	"support-inbox/backend/internal/httpx"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	status := Status(q.Get("status"))
	switch status {
	case "", StatusOpen, StatusPending, StatusClosed:
	default:
		httpx.WriteError(w, r, httpx.Invalid("Tham số không hợp lệ", map[string]string{"status": "phải là open, pending hoặc closed"}))
		return
	}

	limit := 20
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			httpx.WriteError(w, r, httpx.Invalid("Tham số không hợp lệ", map[string]string{"limit": "phải từ 1 đến 100"}))
			return
		}
		limit = n
	}

	var cursor *Cursor
	if v := q.Get("cursor"); v != "" {
		c, err := DecodeCursor(v)
		if err != nil {
			httpx.WriteError(w, r, HTTPError(err))
			return
		}
		cursor = &c
	}

	tickets, next, err := h.service.List(r.Context(), status, cursor, limit)
	if err != nil {
		httpx.WriteError(w, r, HTTPError(err))
		return
	}
	resp := struct {
		Tickets    []Ticket `json:"tickets"`
		NextCursor *string  `json:"nextCursor"`
	}{Tickets: tickets}
	if next != nil {
		s := next.Encode()
		resp.NextCursor = &s
	}
	httpx.JSON(w, http.StatusOK, resp)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := PathID(r)
	if err != nil {
		httpx.WriteError(w, r, HTTPError(err))
		return
	}
	t, err := h.service.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, HTTPError(err))
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]Ticket{"ticket": t})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := PathID(r)
	if err != nil {
		httpx.WriteError(w, r, HTTPError(err))
		return
	}
	var req struct {
		Status Status `json:"status"`
	}
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := h.service.SetStatus(r.Context(), id, req.Status)
	if err != nil {
		httpx.WriteError(w, r, HTTPError(err))
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]Ticket{"ticket": t})
}

// PathID đọc {id} trên đường dẫn. Id không phải số thì coi như không có ticket đó.
func PathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrNotFound
	}
	return id, nil
}

// HTTPError đổi lỗi nghiệp vụ của ticket sang lỗi HTTP; lỗi khác giữ nguyên (thành 500).
func HTTPError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return httpx.NotFound("Không tìm thấy ticket")
	case errors.Is(err, ErrClosed):
		return &httpx.Error{Status: http.StatusConflict, Code: "ticket_closed", Message: "Ticket đã đóng"}
	case errors.Is(err, ErrOpenTicketExists):
		return &httpx.Error{Status: http.StatusConflict, Code: "open_ticket_exists", Message: "Khách đã có một ticket khác chưa đóng"}
	case errors.Is(err, ErrInvalidStatus):
		return httpx.Invalid("Trạng thái không hợp lệ", map[string]string{"status": "phải là open hoặc closed"})
	case errors.Is(err, ErrInvalidCursor):
		return httpx.Invalid("Tham số không hợp lệ", map[string]string{"cursor": "không hợp lệ"})
	default:
		return err
	}
}
