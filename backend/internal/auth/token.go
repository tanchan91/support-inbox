package auth

import (
	"errors"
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

// Verify returns the user id and the session expiry if the token is valid.
func (t *Tokens) Verify(token string) (userID int64, expiresAt time.Time, err error) {
	var claims jwt.RegisteredClaims
	_, err = jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return t.secret, nil },
		// Pin the algorithm: do not let the token header decide how it is verified.
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		// By default the library accepts a token without exp, which would live forever.
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(t.now),
	)
	if err != nil {
		return 0, time.Time{}, err
	}
	// Agent tokens carry no audience. Refusing any audience keeps a customer's chat token
	// from working here, even if both kinds were signed with the same key.
	if len(claims.Audience) != 0 {
		return 0, time.Time{}, errors.New("token is meant for another audience")
	}
	userID, err = strconv.ParseInt(claims.Subject, 10, 64)
	return userID, claims.ExpiresAt.Time, err
}
