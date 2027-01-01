package config

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	env := map[string]string{
		"DATABASE_URL":  "postgres://x",
		"MONGO_URI":     "mongodb://x",
		"JWT_SECRET":    strings.Repeat("s", 32),
		"INBOUND_TOKEN": "t",
	}
	getenv := func(k string) string { return env[k] }

	c, err := Load(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":8080" || c.MongoDatabase != "support_inbox" || c.CookieSecure {
		t.Fatalf("defaults: %+v", c)
	}

	env["JWT_SECRET"] = "short"
	env["INBOUND_TOKEN"] = ""
	env["COOKIE_SECURE"] = "yes please"
	_, err = Load(getenv)
	if err == nil {
		t.Fatal("want error")
	}
	for _, name := range []string{"JWT_SECRET", "INBOUND_TOKEN", "COOKIE_SECURE"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not mention %s: %v", name, err)
		}
	}
}
