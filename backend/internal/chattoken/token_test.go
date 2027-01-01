package chattoken

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"support-inbox/backend/internal/auth"
)

var secret = strings.Repeat("s", 32)

func TestRoundTrip(t *testing.T) {
	tokens := New(secret, time.Now)
	first, err := tokens.Issue("Khách", "a@example.com")
	if err != nil {
		t.Fatal(err)
	}
	second, _ := tokens.Issue("Khách", "a@example.com")
	a, err := tokens.Verify(first)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := tokens.Verify(second)
	if a.Name != "Khách" || a.Email != "a@example.com" || !strings.HasPrefix(a.Ref(), "chat:") || a.ID == b.ID {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
}

func TestRejects(t *testing.T) {
	tokens := New(secret, time.Now)
	good, _ := tokens.Issue("A", "a@example.com")

	expired, _ := New(secret, func() time.Time { return time.Now().Add(-TTL - time.Hour) }).Issue("A", "a@example.com")
	otherKey, _ := New(strings.Repeat("x", 32), time.Now).Issue("A", "a@example.com")
	sign := func(method jwt.SigningMethod, key any, c claims) string {
		s, err := jwt.NewWithClaims(method, c).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	valid := claims{RegisteredClaims: jwt.RegisteredClaims{
		Subject: "id", Audience: jwt.ClaimStrings{"chat"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}, Email: "a@example.com"}
	noExpiry, noAudience, noSubject := valid, valid, valid
	noExpiry.ExpiresAt, noAudience.Audience, noSubject.Subject = nil, nil, ""

	for name, token := range map[string]string{
		"empty":       "",
		"tampered":    good + "x",
		"expired":     expired,
		"other key":   otherKey,
		"HS512":       sign(jwt.SigningMethodHS512, []byte(secret), valid),
		"unsigned":    sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid),
		"no expiry":   sign(jwt.SigningMethodHS256, []byte(secret), noExpiry),
		"no audience": sign(jwt.SigningMethodHS256, []byte(secret), noAudience),
		"no subject":  sign(jwt.SigningMethodHS256, []byte(secret), noSubject),
	} {
		if s, err := tokens.Verify(token); err == nil {
			t.Errorf("%s accepted: %+v", name, s)
		}
	}
}

// Even when somebody configures the same secret for both, neither kind of token works
// as the other.
func TestAgentAndChatTokensDoNotMix(t *testing.T) {
	chat := New(secret, time.Now)
	agent := auth.NewTokens(secret, time.Now)

	agentToken, err := agent.Issue(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := chat.Verify(agentToken); err == nil {
		t.Error("agent token accepted as chat token")
	}

	chatToken, _ := chat.Issue("A", "a@example.com")
	if _, _, err := agent.Verify(chatToken); err == nil {
		t.Error("chat token accepted as agent token")
	}
	// A chat token's subject is not a number, so also try one that would parse as a user
	// id: only the audience check can stop this one.
	forged, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: "1", Audience: jwt.ClaimStrings{"chat"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := agent.Verify(forged); err == nil {
		t.Error("token with the chat audience accepted as agent token")
	}
}
