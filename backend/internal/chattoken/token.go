// Package chattoken signs and verifies the cookie of a web chat session. Everything
// about the customer is inside the token, so intake can check a session without a
// database.
package chattoken

import (
	"crypto/rand"
	"errors"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	CookieName = "chat_session"
	TTL        = 30 * 24 * time.Hour
	// RefPrefix starts the customer_ref of a chat customer. The colon keeps it apart from
	// an email address, which is the ref on channels without their own ids.
	RefPrefix = "chat:"

	// audience separates these tokens from agent tokens, which have none.
	audience = "chat"
)

type Session struct {
	ID        string
	Name      string
	Email     string
	ExpiresAt time.Time
}

// Ref identifies the customer. It comes from the random session id and not from the
// email, which anybody can type.
func (s Session) Ref() string { return RefPrefix + s.ID }

type claims struct {
	jwt.RegisteredClaims
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Tokens struct {
	secret []byte
	now    func() time.Time
}

func New(secret string, now func() time.Time) *Tokens {
	return &Tokens{secret: []byte(secret), now: now}
}

// Issue starts a new session for a customer.
func (t *Tokens) Issue(name, email string) (string, error) {
	now := t.now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   rand.Text(), // at least 128 bits of randomness
			Audience:  jwt.ClaimStrings{audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(TTL)),
		},
		Name:  name,
		Email: email,
	}).SignedString(t.secret)
}

func (t *Tokens) Verify(token string) (Session, error) {
	var c claims
	_, err := jwt.ParseWithClaims(token, &c,
		func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithAudience(audience),
		jwt.WithTimeFunc(t.now),
	)
	if err != nil {
		return Session{}, err
	}
	if c.Subject == "" || c.Email == "" {
		return Session{}, errors.New("incomplete chat token")
	}
	return Session{ID: c.Subject, Name: c.Name, Email: c.Email, ExpiresAt: c.ExpiresAt.Time}, nil
}

// FromRequest reads and verifies the session cookie.
func (t *Tokens) FromRequest(r *http.Request) (Session, error) {
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return Session{}, err
	}
	return t.Verify(cookie.Value)
}
