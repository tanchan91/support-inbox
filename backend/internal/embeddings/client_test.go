package embeddings

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbed(t *testing.T) {
	reply, status := `{"embeddings":[[1,0.5],[0,1]]}`, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/api/embed" || string(body) != `{"input":["a","b"],"model":"m"}` {
			t.Errorf("request %s %s", r.URL.Path, body)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	client := New(srv.URL+"/", "m")

	vectors, err := client.Embed(context.Background(), []string{"a", "b"})
	if err != nil || len(vectors) != 2 || vectors[0][1] != 0.5 {
		t.Fatalf("got %v, %v", vectors, err)
	}

	reply = `{"embeddings":[[1]]}`
	if _, err := client.Embed(context.Background(), []string{"a", "b"}); err == nil {
		t.Fatal("a missing vector was accepted")
	}

	reply, status = `{"error":"model not found"}`, http.StatusNotFound
	_, err = client.Embed(context.Background(), []string{"a", "b"})
	if err == nil || !strings.Contains(err.Error(), "model not found") {
		t.Fatalf("got %v", err)
	}
}
