// Package config đọc cấu hình từ biến môi trường. Mỗi tiến trình chỉ đòi những
// biến nó thật sự dùng, để intake không cần biết mật khẩu database.
package config

import (
	"errors"
	"fmt"
	"strconv"
)

type API struct {
	HTTPAddr      string
	DatabaseURL   string
	MongoURI      string
	MongoDatabase string
	RedisURL      string
	JWTSecret     string
	CookieSecure  bool
	TrustProxy    bool
}

type Intake struct {
	HTTPAddr     string
	RabbitMQURL  string
	InboundToken string
}

type Worker struct {
	HTTPAddr      string
	DatabaseURL   string
	MongoURI      string
	MongoDatabase string
	RedisURL      string
	RabbitMQURL   string
	Concurrency   int
}

type Migrate struct {
	DatabaseURL       string
	MongoURI          string
	MongoDatabase     string
	SeedAgentEmail    string
	SeedAgentPassword string
	SeedAgentName     string
}

// HTTPAddr tách riêng vì lệnh healthcheck chỉ cần địa chỉ, không cần cả cấu hình.
func HTTPAddr(getenv func(string) string) string {
	return orDefault(getenv("HTTP_ADDR"), ":8080")
}

// Các hàm Load nhận getenv (thường là os.Getenv) để test không phải sửa biến môi
// trường thật. Mọi lỗi được gom lại để người vận hành sửa một lần.

func LoadAPI(getenv func(string) string) (API, error) {
	l := loader{getenv: getenv}
	c := API{
		HTTPAddr:      HTTPAddr(getenv),
		DatabaseURL:   l.required("DATABASE_URL"),
		MongoURI:      l.required("MONGO_URI"),
		MongoDatabase: l.mongoDatabase(),
		RedisURL:      l.required("REDIS_URL"),
		JWTSecret:     getenv("JWT_SECRET"),
		CookieSecure:  l.boolean("COOKIE_SECURE"),
		TrustProxy:    l.boolean("TRUST_PROXY"),
	}
	// HS256 cần khoá ít nhất bằng độ dài hash (256 bit), ngắn hơn thì dễ bị dò.
	if len(c.JWTSecret) < 32 {
		l.errs = append(l.errs, errors.New("JWT_SECRET must be at least 32 bytes"))
	}
	return c, errors.Join(l.errs...)
}

func LoadIntake(getenv func(string) string) (Intake, error) {
	l := loader{getenv: getenv}
	c := Intake{
		HTTPAddr:     HTTPAddr(getenv),
		RabbitMQURL:  l.required("RABBITMQ_URL"),
		InboundToken: l.required("INBOUND_TOKEN"),
	}
	return c, errors.Join(l.errs...)
}

func LoadWorker(getenv func(string) string) (Worker, error) {
	l := loader{getenv: getenv}
	c := Worker{
		HTTPAddr:      HTTPAddr(getenv),
		DatabaseURL:   l.required("DATABASE_URL"),
		MongoURI:      l.required("MONGO_URI"),
		MongoDatabase: l.mongoDatabase(),
		RedisURL:      l.required("REDIS_URL"),
		RabbitMQURL:   l.required("RABBITMQ_URL"),
		Concurrency:   8,
	}
	if v := getenv("WORKER_CONCURRENCY"); v != "" {
		n, err := strconv.Atoi(v)
		// 65535 là giới hạn của prefetch trong AMQP.
		if err != nil || n < 1 || n > 65535 {
			l.errs = append(l.errs, errors.New("WORKER_CONCURRENCY must be between 1 and 65535"))
		}
		c.Concurrency = n
	}
	return c, errors.Join(l.errs...)
}

// LoadReplay dành cho lệnh replay-dead, chỉ nói chuyện với RabbitMQ.
func LoadReplay(getenv func(string) string) (rabbitMQURL string, err error) {
	l := loader{getenv: getenv}
	rabbitMQURL = l.required("RABBITMQ_URL")
	return rabbitMQURL, errors.Join(l.errs...)
}

func LoadMigrate(getenv func(string) string) (Migrate, error) {
	l := loader{getenv: getenv}
	c := Migrate{
		DatabaseURL:       l.required("DATABASE_URL"),
		MongoURI:          l.required("MONGO_URI"),
		MongoDatabase:     l.mongoDatabase(),
		SeedAgentEmail:    getenv("SEED_AGENT_EMAIL"),
		SeedAgentPassword: getenv("SEED_AGENT_PASSWORD"),
		SeedAgentName:     getenv("SEED_AGENT_NAME"),
	}
	return c, errors.Join(l.errs...)
}

type loader struct {
	getenv func(string) string
	errs   []error
}

func (l *loader) required(name string) string {
	v := l.getenv(name)
	if v == "" {
		l.errs = append(l.errs, fmt.Errorf("%s is required", name))
	}
	return v
}

func (l *loader) boolean(name string) bool {
	v := l.getenv(name)
	if v == "" {
		return false
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %w", name, err))
	}
	return b
}

func (l *loader) mongoDatabase() string {
	return orDefault(l.getenv("MONGO_DATABASE"), "support_inbox")
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
