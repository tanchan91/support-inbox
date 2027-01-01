package auth

import (
	"context"
	"errors"
	"net/http"

	"support-inbox/backend/internal/httpx"
)

const cookieName = "session"

type Handler struct {
	service      *Service
	tokens       *Tokens
	users        UserStore
	cookieSecure bool
}

func NewHandler(service *Service, tokens *Tokens, users UserStore, cookieSecure bool) *Handler {
	return &Handler{service: service, tokens: tokens, users: users, cookieSecure: cookieSecure}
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

	user, err := h.service.Login(r.Context(), req.Email, req.Password)
	if errors.Is(err, ErrInvalidCredentials) {
		err = &httpx.Error{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "Email hoặc mật khẩu không đúng"}
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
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

type userKey struct{}

// UserFrom lấy người dùng do RequireUser gắn vào context.
func UserFrom(ctx context.Context) User {
	u, _ := ctx.Value(userKey{}).(User)
	return u
}

// RequireUser chỉ cho request có phiên hợp lệ đi tiếp.
func (h *Handler) RequireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			httpx.WriteError(w, r, httpx.Unauthorized())
			return
		}
		id, err := h.tokens.Verify(cookie.Value)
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
		next(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
	}
}
