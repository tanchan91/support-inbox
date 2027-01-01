// Package config đọc cấu hình từ biến môi trường.
package config

import (
	"errors"
	"fmt"
	"strconv"
)

type Config struct {
	HTTPAddr      string
	DatabaseURL   string
	MongoURI      string
	MongoDatabase string
	JWTSecret     string
	InboundToken  string
	CookieSecure  bool

	SeedAgentEmail    string
	SeedAgentPassword string
	SeedAgentName     string
}

// HTTPAddr tách riêng vì lệnh healthcheck chỉ cần địa chỉ, không cần cả cấu hình.
func HTTPAddr(getenv func(string) string) string {
	return orDefault(getenv("HTTP_ADDR"), ":8080")
}

// Load nhận getenv (thường là os.Getenv) để test không phải sửa biến môi trường thật.
// Mọi lỗi được gom lại để người vận hành sửa một lần.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		HTTPAddr:          HTTPAddr(getenv),
		DatabaseURL:       getenv("DATABASE_URL"),
		MongoURI:          getenv("MONGO_URI"),
		MongoDatabase:     orDefault(getenv("MONGO_DATABASE"), "support_inbox"),
		JWTSecret:         getenv("JWT_SECRET"),
		InboundToken:      getenv("INBOUND_TOKEN"),
		SeedAgentEmail:    getenv("SEED_AGENT_EMAIL"),
		SeedAgentPassword: getenv("SEED_AGENT_PASSWORD"),
		SeedAgentName:     getenv("SEED_AGENT_NAME"),
	}

	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if c.MongoURI == "" {
		errs = append(errs, errors.New("MONGO_URI is required"))
	}
	// HS256 cần khoá ít nhất bằng độ dài hash (256 bit), ngắn hơn thì dễ bị dò.
	if len(c.JWTSecret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 bytes"))
	}
	if c.InboundToken == "" {
		errs = append(errs, errors.New("INBOUND_TOKEN is required"))
	}
	if v := getenv("COOKIE_SECURE"); v != "" {
		secure, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("COOKIE_SECURE: %w", err))
		}
		c.CookieSecure = secure
	}
	return c, errors.Join(errs...)
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
