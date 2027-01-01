// Package config reads configuration from environment variables. Each process requires
// only the variables it actually uses, so intake does not need the database password.
package config

import (
	"errors"
	"fmt"
	"net/mail"
	"strconv"
)

type API struct {
	HTTPAddr      string
	DatabaseURL   string
	MongoURI      string
	MongoDatabase string
	RedisURL      string
	JWTSecret     string
	ChatSecret    string
	CookieSecure  bool
	TrustProxy    bool
}

type Intake struct {
	HTTPAddr     string
	RabbitMQURL  string
	InboundToken string
	ChatSecret   string
	CookieSecure bool
	MailFrom     mail.Address
}

type Sender struct {
	HTTPAddr      string
	DatabaseURL   string
	MongoURI      string
	MongoDatabase string
	RedisURL      string
	MailFrom      mail.Address
	SMTPAddr      string
	SMTPUsername  string
	SMTPPassword  string
	SMTPStartTLS  bool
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

// HTTPAddr is separate because the healthcheck command only needs the address, not the
// whole configuration.
func HTTPAddr(getenv func(string) string) string {
	return orDefault(getenv("HTTP_ADDR"), ":8080")
}

// The Load functions take getenv (usually os.Getenv) so tests do not have to change
// real environment variables. All errors are collected so the operator can fix them in
// one go.

func LoadAPI(getenv func(string) string) (API, error) {
	l := loader{getenv: getenv}
	c := API{
		HTTPAddr:      HTTPAddr(getenv),
		DatabaseURL:   l.required("DATABASE_URL"),
		MongoURI:      l.required("MONGO_URI"),
		MongoDatabase: l.mongoDatabase(),
		RedisURL:      l.required("REDIS_URL"),
		JWTSecret:     l.secret("JWT_SECRET"),
		ChatSecret:    l.secret("CHAT_SECRET"),
		CookieSecure:  l.boolean("COOKIE_SECURE"),
		TrustProxy:    l.boolean("TRUST_PROXY"),
	}

	return c, errors.Join(l.errs...)
}

func LoadIntake(getenv func(string) string) (Intake, error) {
	l := loader{getenv: getenv}
	c := Intake{
		HTTPAddr:     HTTPAddr(getenv),
		RabbitMQURL:  l.required("RABBITMQ_URL"),
		InboundToken: l.required("INBOUND_TOKEN"),
		ChatSecret:   l.secret("CHAT_SECRET"),
		CookieSecure: l.boolean("COOKIE_SECURE"),
		MailFrom:     l.mailFrom(),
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
		// 65535 is the prefetch limit in AMQP.
		if err != nil || n < 1 || n > 65535 {
			l.errs = append(l.errs, errors.New("WORKER_CONCURRENCY must be between 1 and 65535"))
		}
		c.Concurrency = n
	}
	return c, errors.Join(l.errs...)
}

func LoadSender(getenv func(string) string) (Sender, error) {
	l := loader{getenv: getenv}
	c := Sender{
		HTTPAddr:      HTTPAddr(getenv),
		DatabaseURL:   l.required("DATABASE_URL"),
		MongoURI:      l.required("MONGO_URI"),
		MongoDatabase: l.mongoDatabase(),
		RedisURL:      l.required("REDIS_URL"),
		MailFrom:      l.mailFrom(),
		SMTPAddr:      orDefault(getenv("SMTP_ADDR"), "mailpit:1025"),
		SMTPUsername:  getenv("SMTP_USERNAME"),
		SMTPPassword:  getenv("SMTP_PASSWORD"),
	}
	switch orDefault(getenv("SMTP_TLS"), "none") {
	case "starttls":
		c.SMTPStartTLS = true
	case "none":
		// Never send a password over an unencrypted connection.
		if c.SMTPUsername != "" {
			l.errs = append(l.errs, errors.New("SMTP_USERNAME needs SMTP_TLS=starttls"))
		}
	default:
		l.errs = append(l.errs, errors.New("SMTP_TLS must be none or starttls"))
	}
	return c, errors.Join(l.errs...)
}

// LoadReplay is for the replay-dead command, which only talks to RabbitMQ.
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

// secret reads a signing key. HS256 needs one at least as long as the hash (256 bits); a
// shorter one is easy to brute force.
func (l *loader) secret(name string) string {
	v := l.getenv(name)
	if len(v) < 32 {
		l.errs = append(l.errs, fmt.Errorf("%s must be at least 32 bytes", name))
	}
	return v
}

func (l *loader) mailFrom() mail.Address {
	address, err := mail.ParseAddress(orDefault(l.getenv("MAIL_FROM"), "Hỗ trợ <support@example.com>"))
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("MAIL_FROM: %w", err))
		return mail.Address{}
	}
	return *address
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
