package httpx

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDecode(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		status int // 0 means success
	}{
		{"ok", `{"name":"a"}`, 0},
		{"trailing space", "{\"name\":\"a\"}\n  ", 0},
		{"empty", ``, http.StatusBadRequest},
		{"broken", `{"name":`, http.StatusBadRequest},
		{"wrong type", `{"name":1}`, http.StatusBadRequest},
		{"unknown field", `{"name":"a","x":1}`, http.StatusBadRequest},
		{"trailing value", `{"name":"a"}{}`, http.StatusBadRequest},
		{"trailing garbage", `{"name":"a"}]`, http.StatusBadRequest},
		{"too large", `{"name":"` + strings.Repeat("a", maxBodyBytes) + `"}`, http.StatusRequestEntityTooLarge},
		{"too large after value", `{"name":"a"}` + strings.Repeat(" ", maxBodyBytes), http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			var dst struct {
				Name string `json:"name"`
			}
			err := Decode(httptest.NewRecorder(), r, &dst)
			if tt.status == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var e *Error
			if !errors.As(err, &e) || e.Status != tt.status {
				t.Fatalf("err = %v, want status %d", err, tt.status)
			}
		})
	}
}

func TestWriteError(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	w := httptest.NewRecorder()
	WriteError(w, r, Invalid("sai", map[string]string{"body": "trống"}))
	want := `{"error":{"code":"invalid_request","message":"sai","fields":{"body":"trống"}}}` + "\n"
	if w.Code != http.StatusBadRequest || w.Body.String() != want {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}

	w = httptest.NewRecorder()
	WriteError(w, r, errors.New("password=secret"))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("internal error leaked: %d %s", w.Code, w.Body)
	}
}

func TestWrapRecoversPanic(t *testing.T) {
	h := Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }),
		slog.New(slog.NewJSONHandler(io.Discard, nil)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"internal"`) {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if w.Header().Get("X-Request-ID") == "" {
		t.Fatal("missing request id")
	}
}

func TestTimeoutReturnsJSONError(t *testing.T) {
	// The handler simulates a database that does not answer until the context expires.
	h := Timeout(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			WriteError(w, r, r.Context().Err())
		case <-time.After(5 * time.Second):
			t.Error("context has no deadline")
		}
	}), 10*time.Millisecond)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"code":"internal"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}
