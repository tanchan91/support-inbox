package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"support-inbox/backend/internal/httpx"
)

const cookieName = "session"

// LoginLimiter chặn dò mật khẩu.
type LoginLimiter interface {
	// Allow tính thêm một lần thử; ok là false khi đã thử sai quá nhiều.
	Allow(r *http.Request, email string) (retryAfter time.Duration, ok bool)
	// Reset xoá bộ đếm sau khi đăng nhập đúng.
	Reset(r *http.Request, email string)
}

type Handler struct {
	service      *Service
	tokens       *Tokens
	users        UserStore
	limiter      LoginLimiter
	cookieSecure bool
}

func NewHandler(service *Service, tokens *Tokens, users UserStore, limiter LoginLimiter, cookieSecure bool) *Handler {
	return &Handler{service: service, tokens: tokens, users: users, limiter: limiter, cookieSecure: cookieSecure}
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	fields := map[string]string{}
	if req.Email == "" {
		fields["email"] = "không được để trống"
	}
	if req.Password == "" {
		fields["password"] = "không được để trống"
	}
	if len(fields) > 0 {
		httpx.WriteError(w, r, httpx.Invalid("Thiếu email hoặc mật khẩu", fields))
		return
	}

	// Chuẩn hoá trước khi đếm, nếu không đổi hoa thường là có bộ đếm mới.
	email := normalizeEmail(req.Email)
	// Kiểm tra trước bcrypt: request bị chặn không được tốn CPU băm mật khẩu.
	if retryAfter, ok := h.limiter.Allow(r, email); !ok {
		// Làm tròn lên để client không thử lại sớm hơn hạn.
		seconds := int((retryAfter + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_many_attempts", Message: "Đăng nhập sai quá nhiều lần, vui lòng thử lại sau"})
		return
	}

	user, err := h.service.Login(r.Context(), req.Email, req.Password)
	if errors.Is(err, ErrInvalidCredentials) {
		err = &httpx.Error{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "Email hoặc mật khẩu không đúng"}
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.limiter.Reset(r, email)
	token, err := h.tokens.Issue(user.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.setCookie(w, token, int(sessionTTL.Seconds()))
	httpx.JSON(w, http.StatusOK, map[string]User{"user": user})
}

func (h *Handler) Logout(w http.ResponseWriter, _ *http.Request) {
	h.setCookie(w, "", -1) // MaxAge âm: trình duyệt xoá cookie ngay
	w.WriteHeader(http.StatusNoContent)
}

// Me phải được bọc bởi RequireUser.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]User{"user": UserFrom(r.Context())})
}

func (h *Handler) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteStrictMode, // chặn CSRF: trang khác không gửi kèm được cookie
	})
}

type (
	userKey   struct{}
	expiryKey struct{}
)

// UserFrom lấy người dùng do RequireUser gắn vào context.
func UserFrom(ctx context.Context) User {
	u, _ := ctx.Value(userKey{}).(User)
	return u
}

// SessionExpiry là lúc phiên của request hết hạn, cũng do RequireUser gắn vào.
func SessionExpiry(ctx context.Context) time.Time {
	expiresAt, _ := ctx.Value(expiryKey{}).(time.Time)
	return expiresAt
}

// RequireUser chỉ cho request có phiên hợp lệ đi tiếp.
func (h *Handler) RequireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			httpx.WriteError(w, r, httpx.Unauthorized())
			return
		}
		id, expiresAt, err := h.tokens.Verify(cookie.Value)
		if err != nil {
			httpx.WriteError(w, r, httpx.Unauthorized())
			return
		}
		// Đọc lại từ database để tài khoản đã xoá không dùng tiếp được token cũ.
		user, err := h.users.FindByID(r.Context(), id)
		if errors.Is(err, ErrUserNotFound) {
			err = httpx.Unauthorized()
		}
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		ctx := context.WithValue(r.Context(), userKey{}, user)
		ctx = context.WithValue(ctx, expiryKey{}, expiresAt)
		next(w, r.WithContext(ctx))
	}
}
