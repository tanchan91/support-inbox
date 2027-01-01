package ticket

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"support-inbox/backend/internal/httpx"
)

const maxQueryRunes = 100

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

	search, err := textParam(q, "q")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if utf8.RuneCountInString(search) > maxQueryRunes {
		httpx.WriteError(w, r, httpx.Invalid("Tham số không hợp lệ", map[string]string{"q": "tối đa 100 ký tự"}))
		return
	}
	email, err := textParam(q, "customerEmail")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	filter := Filter{Status: status, Query: search, CustomerEmail: strings.ToLower(email)}

	filter.Topic = Topic(q.Get("topic"))
	if filter.Topic != "" && filter.Topic != TopicNone && !slices.Contains(Topics, filter.Topic) {
		httpx.WriteError(w, r, httpx.Invalid("Tham số không hợp lệ", map[string]string{"topic": "phải là một chủ đề hoặc none"}))
		return
	}
	switch q.Get("urgent") {
	case "":
	case "true":
		filter.Urgent = new(true)
	case "false":
		filter.Urgent = new(false)
	default:
		httpx.WriteError(w, r, httpx.Invalid("Tham số không hợp lệ", map[string]string{"urgent": "phải là true hoặc false"}))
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

	tickets, next, err := h.service.List(r.Context(), filter, cursor, limit)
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

func (h *Handler) Counts(w http.ResponseWriter, r *http.Request) {
	counts, err := h.service.Counts(r.Context())
	if err != nil {
		httpx.WriteError(w, r, HTTPError(err))
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]map[Status]int{"counts": counts})
}

// textParam reads a text parameter and trims it. A query string can carry %00 or %ff,
// and PostgreSQL rejects those bytes, so block them here to return 400 instead of 500.
func textParam(q url.Values, name string) (string, error) {
	v := q.Get(name)
	if !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
		return "", httpx.Invalid("Tham số không hợp lệ", map[string]string{name: "chứa ký tự không hợp lệ"})
	}
	return strings.TrimSpace(v), nil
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

// UpdateLabels serves PATCH /api/tickets/{id}/labels.
func (h *Handler) UpdateLabels(w http.ResponseWriter, r *http.Request) {
	id, err := PathID(r)
	if err != nil {
		httpx.WriteError(w, r, HTTPError(err))
		return
	}
	// Raw values, because decoding into pointers cannot tell null from a missing field.
	var req struct {
		Topic  json.RawMessage `json:"topic"`
		Urgent json.RawMessage `json:"urgent"`
	}
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	topic, err := label[Topic]("topic", req.Topic)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	urgent, err := label[bool]("urgent", req.Urgent)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := h.service.SetLabels(r.Context(), id, topic, urgent)
	if err != nil {
		httpx.WriteError(w, r, HTTPError(err))
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]Ticket{"ticket": t})
}

// label reads one optional field of a label update: nil when it was not sent.
func label[T any](name string, raw json.RawMessage) (*T, error) {
	if raw == nil {
		return nil, nil
	}
	var v *T
	if err := json.Unmarshal(raw, &v); err != nil || v == nil {
		return nil, httpx.Invalid("Nhãn không hợp lệ", map[string]string{name: "giá trị không hợp lệ"})
	}
	return v, nil
}

// PathID reads {id} from the path. A non-numeric id is treated as a ticket that does not
// exist.
func PathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrNotFound
	}
	return id, nil
}

// HTTPError converts ticket domain errors to HTTP errors; other errors are returned
// unchanged (and become 500).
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
	case errors.Is(err, ErrInvalidTopic):
		return httpx.Invalid("Nhãn không hợp lệ", map[string]string{"topic": "không có chủ đề này"})
	case errors.Is(err, ErrNoLabels):
		return httpx.Invalid("Cần gửi topic hoặc urgent", nil)
	default:
		return err
	}
}
