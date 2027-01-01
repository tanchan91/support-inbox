//go:build integration

// Package integration runs the real processes against a real PostgreSQL, MongoDB,
// RabbitMQ and Redis.
//
//	TEST_DATABASE_URL=... TEST_MONGO_URI=... TEST_RABBITMQ_URL=... TEST_REDIS_URL=... \
//	    go test -tags integration ./internal/integration
package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"support-inbox/backend/internal/auth"
	"support-inbox/backend/internal/chat"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/database"
	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/server"
	"support-inbox/backend/internal/ticket"
)

const (
	inboundToken  = "test-inbound-token"
	agentEmail    = "agent@example.com"
	agentPassword = "test-password"
)

// The two kinds of session are signed with different keys, like in production.
var (
	jwtSecret  = strings.Repeat("k", 32)
	chatSecret = strings.Repeat("c", 32)
)

var logger = slog.New(slog.NewJSONHandler(io.Discard, nil))

type app struct {
	// name is this test's own prefix for the schema, database, keys, channel and queues.
	name   string
	url    string
	client *http.Client
	pool   *pgxpool.Pool
	rdb    *redis.Client
	hub    *realtime.Hub
	mongo  *mongo.Database
	// channel is this test's Redis pub/sub channel.
	channel string
	// inbox is the same service the worker uses.
	inbox *inbox.Service
}

type options struct {
	now          func() time.Time
	trustProxy   bool
	writeTimeout time.Duration
}

func env(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Fatalf("%s must be set", name)
	}
	return v
}

// newApp sets up the api on its own PostgreSQL schema, Mongo database and Redis prefix,
// and deletes only those when done.
func newApp(t *testing.T, opts options) *app {
	t.Helper()
	t.Parallel()
	databaseURL, mongoURI, redisURL := env(t, "TEST_DATABASE_URL"), env(t, "TEST_MONGO_URI"), env(t, "TEST_REDIS_URL")
	if opts.now == nil {
		opts.now = time.Now
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name := "it_" + strings.ToLower(rand.Text()[:12])

	admin, err := database.ConnectPostgres(ctx, databaseURL)
	must(t, err)
	t.Cleanup(admin.Close)
	schema := pgx.Identifier{name}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	must(t, err)
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})

	cfg, err := pgxpool.ParseConfig(databaseURL)
	must(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	cfg.MaxConns = 5 // tests run in parallel and must not use up all connections
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(t, err)
	t.Cleanup(pool.Close) // cleanups run in reverse: pool closes before schema drop
	must(t, database.Migrate(ctx, pool))

	mongoClient, err := database.ConnectMongo(ctx, mongoURI)
	must(t, err)
	mongoDB := mongoClient.Database(name)
	t.Cleanup(func() {
		if err := mongoDB.Drop(context.Background()); err != nil {
			t.Errorf("drop mongo database: %v", err)
		}
		_ = mongoClient.Disconnect(context.Background())
	})
	must(t, conversation.NewRepo(mongoDB).EnsureIndexes(ctx))
	must(t, auth.Seed(ctx, auth.NewRepo(pool), agentEmail, agentPassword, "Agent"))

	// The client name lets the test find its own connections in Redis.
	sep := "?"
	if strings.Contains(redisURL, "?") {
		sep = "&"
	}
	rdb, err := database.NewRedis(redisURL + sep + "client_name=" + name)
	must(t, err)
	t.Cleanup(func() {
		keys := rdb.Scan(context.Background(), 0, name+":*", 100).Iterator()
		for keys.Next(context.Background()) {
			rdb.Del(context.Background(), keys.Val())
		}
		_ = rdb.Close()
	})

	hub, chatHub := realtime.NewHub(), realtime.NewHub()
	channel := name + ":" + realtime.Channel
	subscribeCtx, stopSubscribe := context.WithCancel(context.Background())
	subscribed := make(chan struct{})
	go func() {
		defer close(subscribed)
		fanout := realtime.Fanout{Agents: hub, Chat: chatHub, RefOf: chat.RefLookup(ticket.NewRepo(pool))}
		realtime.Subscribe(subscribeCtx, rdb, channel, fanout, logger)
	}()
	t.Cleanup(func() {
		hub.Close()
		chatHub.Close()
		stopSubscribe()
		<-subscribed
	})
	// Pub/sub does not keep events, so wait for the subscription before starting.
	eventually(t, func() bool {
		n, err := rdb.PubSubNumSub(ctx, channel).Result()
		return err == nil && n[channel] == 1
	})

	handler, err := server.New(server.Deps{
		Postgres:    pool,
		Mongo:       mongoDB,
		Redis:       rdb,
		RedisPrefix: name + ":",
		Hub:         hub,
		ChatHub:     chatHub,
		JWTSecret:   jwtSecret,
		ChatSecret:  chatSecret,
		TrustProxy:  opts.trustProxy,
		Logger:      logger,
		Now:         opts.now,
	})
	must(t, err)
	srv := httptest.NewUnstartedServer(handler)
	srv.Config.WriteTimeout = opts.writeTimeout
	srv.Start()
	t.Cleanup(srv.Close)

	jar, err := cookiejar.New(nil)
	must(t, err)
	return &app{
		name: name, url: srv.URL, client: &http.Client{Jar: jar, Timeout: 20 * time.Second}, pool: pool, rdb: rdb, hub: hub,
		mongo: mongoDB, channel: channel,
		inbox: inbox.NewService(ticket.NewRepo(pool), conversation.NewRepo(mongoDB),
			draft.NewRepo(pool), realtime.NewPublisher(rdb, channel, logger), opts.now),
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// eventually waits until cond is true, for things that happen in the background.
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// do calls the API and requires the expected status.
func (a *app) do(t *testing.T, method, path string, body any, wantStatus int, out any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		must(t, err)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.url+path, reader)
	must(t, err)
	resp, err := a.client.Do(req)
	must(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	must(t, err)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, wantStatus, raw)
	}
	if out != nil {
		must(t, json.Unmarshal(raw, out))
	}
}

func (a *app) login(t *testing.T) {
	t.Helper()
	a.do(t, "POST", "/api/auth/login", map[string]string{"email": agentEmail, "password": agentPassword}, 200, nil)
}

func message(externalID, email string) inbound.Message {
	return inbound.Message{
		ExternalID: externalID, Channel: "web", CustomerEmail: email,
		CustomerName: "Khách", Subject: "Hỏi " + externalID, Body: "Nội dung " + externalID,
	}
}

// receive stores a message the way the worker does, without going through the queue.
func (a *app) receive(t *testing.T, externalID, email string) inbox.Received {
	t.Helper()
	r, err := a.inbox.ReceiveInbound(context.Background(), message(externalID, email), time.Now())
	must(t, err)
	return r
}

type ticketPage struct {
	Tickets    []ticket.Ticket `json:"tickets"`
	NextCursor *string         `json:"nextCursor"`
}

type errorBody struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func (a *app) ticket(t *testing.T, id int64) ticket.Ticket {
	t.Helper()
	var out struct {
		Ticket ticket.Ticket `json:"ticket"`
	}
	a.do(t, "GET", fmt.Sprintf("/api/tickets/%d", id), nil, 200, &out)
	return out.Ticket
}

func (a *app) tickets(t *testing.T) []ticket.Ticket {
	t.Helper()
	var page ticketPage
	a.do(t, "GET", "/api/tickets", nil, 200, &page)
	return page.Tickets
}

func (a *app) messages(t *testing.T, id int64) []conversation.Message {
	t.Helper()
	var out struct {
		Messages []conversation.Message `json:"messages"`
	}
	a.do(t, "GET", fmt.Sprintf("/api/tickets/%d/messages", id), nil, 200, &out)
	return out.Messages
}
