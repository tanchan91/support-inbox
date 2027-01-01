package config

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	env := map[string]string{
		"DATABASE_URL": "postgres://x",
		"MONGO_URI":    "mongodb://x",
		"REDIS_URL":    "redis://x",
		"RABBITMQ_URL": "amqp://x",
		"JWT_SECRET":   strings.Repeat("s", 32),
		"CHAT_SECRET":  strings.Repeat("c", 32),
	}
	getenv := func(k string) string { return env[k] }

	api, err := LoadAPI(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if api.HTTPAddr != ":8080" || api.MongoDatabase != "support_inbox" || api.CookieSecure || api.TrustProxy {
		t.Fatalf("defaults: %+v", api)
	}
	worker, err := LoadWorker(getenv)
	if err != nil || worker.Concurrency != 8 {
		t.Fatalf("worker: %+v %v", worker, err)
	}

	env["JWT_SECRET"] = "short"
	env["CHAT_SECRET"] = "short"
	env["COOKIE_SECURE"] = "yes please"
	env["TRUST_PROXY"] = "maybe"
	env["WORKER_CONCURRENCY"] = "0"
	_, apiErr := LoadAPI(getenv)
	_, workerErr := LoadWorker(getenv)
	_, intakeErr := LoadIntake(getenv)
	for err, names := range map[error][]string{
		apiErr:    {"JWT_SECRET", "CHAT_SECRET", "COOKIE_SECURE", "TRUST_PROXY"},
		workerErr: {"WORKER_CONCURRENCY"},
		intakeErr: {"INBOUND_TOKEN", "CHAT_SECRET", "COOKIE_SECURE"},
	} {
		for _, name := range names {
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("error does not mention %s: %v", name, err)
			}
		}
	}
}

// intake must require only its own variables.
func TestIntakeNeedsNoDatabase(t *testing.T) {
	env := map[string]string{"RABBITMQ_URL": "amqp://x", "INBOUND_TOKEN": "t", "CHAT_SECRET": strings.Repeat("c", 32)}
	c, err := LoadIntake(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if c.MailFrom.Address != "support@example.com" || c.CookieSecure {
		t.Fatalf("defaults: %+v", c)
	}
}

func TestLoadSender(t *testing.T) {
	env := map[string]string{"DATABASE_URL": "postgres://x", "MONGO_URI": "mongodb://x", "REDIS_URL": "redis://x"}
	getenv := func(k string) string { return env[k] }

	c, err := LoadSender(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if c.SMTPAddr != "mailpit:1025" || c.SMTPStartTLS || c.MailFrom.Name != "Hỗ trợ" {
		t.Fatalf("defaults: %+v", c)
	}

	env["SMTP_USERNAME"], env["SMTP_PASSWORD"] = "u", "p"
	if _, err := LoadSender(getenv); err == nil || !strings.Contains(err.Error(), "SMTP_TLS") {
		t.Fatalf("password without TLS: %v", err)
	}
	env["SMTP_TLS"] = "starttls"
	if c, err := LoadSender(getenv); err != nil || !c.SMTPStartTLS {
		t.Fatalf("starttls: %+v %v", c, err)
	}
	env["SMTP_TLS"], env["MAIL_FROM"] = "ssl", "not an address"
	_, err = LoadSender(getenv)
	for _, name := range []string{"SMTP_TLS", "MAIL_FROM"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("error does not mention %s: %v", name, err)
		}
	}
}

func TestLoadAssistant(t *testing.T) {
	env := map[string]string{"DATABASE_URL": "postgres://x", "MONGO_URI": "mongodb://x", "REDIS_URL": "redis://x"}
	getenv := func(k string) string { return env[k] }

	// No Gemini key is fine: the process runs with AI turned off.
	c, err := LoadAssistant(getenv)
	if err != nil {
		t.Fatal(err)
	}
	wantAI := AI{GeminiModel: "gemini-3.5-flash-lite", RPM: 10}
	wantEmbeddings := Embeddings{URL: "http://ollama:11434", Model: "bge-m3"}
	if c.AI != wantAI || c.Embeddings != wantEmbeddings {
		t.Fatalf("defaults: %+v", c)
	}

	env["AI_RPM"] = "0"
	if _, err := LoadAssistant(getenv); err == nil || !strings.Contains(err.Error(), "AI_RPM") {
		t.Fatalf("AI_RPM=0: %v", err)
	}
}

func TestLoadEval(t *testing.T) {
	if _, _, _, err := LoadEval(func(string) string { return "" }); err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("without a database: %v", err)
	}
}
