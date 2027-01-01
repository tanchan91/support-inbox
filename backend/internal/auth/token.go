package auth

import (
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const sessionTTL = 12 * time.Hour

type Tokens struct {
	secret []byte
	now    func() time.Time
}

func NewTokens(secret string, now func() time.Time) *Tokens {
	return &Tokens{secret: []byte(secret), now: now}
}

func (t *Tokens) Issue(userID int64) (string, error) {
	now := t.now()
	claims := jwt.RegisteredClaims{
		Subject:   strconv.FormatInt(userID, 10),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(sessionTTL)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.secret)
}

// Verify trả về id người dùng và hạn của phiên nếu token hợp lệ.
func (t *Tokens) Verify(token string) (userID int64, expiresAt time.Time, err error) {
	var claims jwt.RegisteredClaims
	_, err = jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return t.secret, nil },
		// Chốt thuật toán: không để header của token tự quyết định cách kiểm tra.
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		// Mặc định thư viện chấp nhận token không có exp, tức là sống mãi.
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(t.now),
	)
	if err != nil {
		return 0, time.Time{}, err
	}
	userID, err = strconv.ParseInt(claims.Subject, 10, 64)
	return userID, claims.ExpiresAt.Time, err
}
