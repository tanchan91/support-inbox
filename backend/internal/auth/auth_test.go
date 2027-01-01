package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestTokens(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	tokens := NewTokens(testSecret, clock)

	sign := func(method jwt.SigningMethod, claims jwt.RegisteredClaims, key any) string {
		s, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	valid := jwt.RegisteredClaims{Subject: "7", ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour))}
	expired := jwt.RegisteredClaims{Subject: "7", ExpiresAt: jwt.NewNumericDate(now.Add(-time.Second))}

	issued, err := tokens.Issue(7)
	if err != nil {
		t.Fatal(err)
	}
	if id, _, err := tokens.Verify(issued); err != nil || id != 7 {
		t.Fatalf("Verify = %d, %v", id, err)
	}

	bad := map[string]string{
		"expired":      sign(jwt.SigningMethodHS256, expired, []byte(testSecret)),
		"no exp":       sign(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "7"}, []byte(testSecret)),
		"wrong alg":    sign(jwt.SigningMethodHS512, valid, []byte(testSecret)),
		"alg none":     sign(jwt.SigningMethodNone, valid, jwt.UnsafeAllowNoneSignatureType),
		"wrong secret": sign(jwt.SigningMethodHS256, valid, []byte("another-secret-another-secret-xx")),
		"garbage":      "abc",
	}
	for name, token := range bad {
		if _, _, err := tokens.Verify(token); err == nil {
			t.Errorf("%s: token accepted", name)
		}
	}
}

type fakeUsers struct{ user User }

func (f fakeUsers) FindByEmail(_ context.Context, email string) (User, error) {
	if email != f.user.Email {
		return User{}, ErrUserNotFound
	}
	return f.user, nil
}

func (f fakeUsers) FindByID(_ context.Context, id int64) (User, error) {
	if id != f.user.ID {
		return User{}, ErrUserNotFound
	}
	return f.user, nil
}

func newTestHandler(t *testing.T) *Handler {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	users := fakeUsers{User{ID: 1, Email: "agent@example.com", Name: "Agent", PasswordHash: string(hash)}}
	service, err := NewService(users)
	if err != nil {
		t.Fatal(err)
	}
	return NewHandler(service, NewTokens(testSecret, time.Now), users, &fakeLimiter{}, true)
}

func TestLogin(t *testing.T) {
	h := newTestHandler(t)
	tests := []struct {
		name, body string
		status     int
		code       string
	}{
		{"ok, email normalized", `{"email":" Agent@Example.com ","password":"pass"}`, 200, ""},
		{"wrong password", `{"email":"agent@example.com","password":"nope"}`, 401, "invalid_credentials"},
		{"unknown email", `{"email":"who@example.com","password":"pass"}`, 401, "invalid_credentials"},
		{"missing fields", `{}`, 400, "invalid_request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.Login(w, httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(tt.body)))
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.code) {
				t.Fatalf("got %d %s", w.Code, w.Body)
			}
			cookies := w.Result().Cookies()
			if tt.status != 200 {
				if len(cookies) != 0 {
					t.Fatal("cookie set on failure")
				}
				return
			}
			if len(cookies) != 1 {
				t.Fatalf("cookies = %v", cookies)
			}
			c := cookies[0]
			if c.Name != "session" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.MaxAge != 12*3600 {
				t.Fatalf("cookie attributes: %+v", c)
			}
			if strings.Contains(w.Body.String(), "$2a$") {
				t.Fatal("password hash leaked")
			}
		})
	}
}

func TestRequireUser(t *testing.T) {
	h := newTestHandler(t)
	good, _ := h.tokens.Issue(1)
	deleted, _ := h.tokens.Issue(99)
	tests := []struct {
		name, token string
		status      int
	}{
		{"no cookie", "", 401},
		{"bad token", "abc", 401},
		{"deleted user", deleted, 401},
		{"ok", good, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
			if tt.token != "" {
				r.AddCookie(&http.Cookie{Name: cookieName, Value: tt.token})
			}
			w := httptest.NewRecorder()
			h.RequireUser(h.Me)(w, r)
			if w.Code != tt.status {
				t.Fatalf("got %d %s", w.Code, w.Body)
			}
		})
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	w := httptest.NewRecorder()
	newTestHandler(t).Logout(w, httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil))
	cookies := w.Result().Cookies()
	if w.Code != http.StatusNoContent || len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatalf("got %d %v", w.Code, cookies)
	}
}

// fakeLimiter blocks when blocked > 0 and records the calls.
type fakeLimiter struct {
	blocked time.Duration
	allowed []string
	resets  []string
}

func (f *fakeLimiter) Allow(_ *http.Request, email string) (time.Duration, bool) {
	f.allowed = append(f.allowed, email)
	return f.blocked, f.blocked == 0
}

func (f *fakeLimiter) Reset(_ *http.Request, email string) { f.resets = append(f.resets, email) }

func TestLoginRateLimit(t *testing.T) {
	h := newTestHandler(t)
	limiter := &fakeLimiter{}
	h.limiter = limiter
	login := func(password string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		body := `{"email":" Agent@Example.com ","password":"` + password + `"}`
		h.Login(w, httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body)))
		return w
	}

	login("nope")
	if len(limiter.resets) != 0 {
		t.Fatal("counter reset on wrong password")
	}
	login("pass")
	if len(limiter.resets) != 1 || limiter.allowed[0] != "agent@example.com" || limiter.resets[0] != "agent@example.com" {
		t.Fatalf("allowed=%v resets=%v", limiter.allowed, limiter.resets)
	}

	// Once blocked, even the correct password does not get in.
	limiter.blocked = 90*time.Second + time.Millisecond
	w := login("pass")
	if w.Code != 429 || w.Header().Get("Retry-After") != "91" || !strings.Contains(w.Body.String(), "too_many_attempts") || len(w.Result().Cookies()) != 0 {
		t.Fatalf("got %d %v %s", w.Code, w.Header(), w.Body)
	}
}
