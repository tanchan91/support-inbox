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
	env["COOKIE_SECURE"] = "yes please"
	env["TRUST_PROXY"] = "maybe"
	env["WORKER_CONCURRENCY"] = "0"
	_, apiErr := LoadAPI(getenv)
	_, workerErr := LoadWorker(getenv)
	_, intakeErr := LoadIntake(getenv)
	for err, names := range map[error][]string{
		apiErr:    {"JWT_SECRET", "COOKIE_SECURE", "TRUST_PROXY"},
		workerErr: {"WORKER_CONCURRENCY"},
		intakeErr: {"INBOUND_TOKEN"},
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
	env := map[string]string{"RABBITMQ_URL": "amqp://x", "INBOUND_TOKEN": "t"}
	if _, err := LoadIntake(func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
}
