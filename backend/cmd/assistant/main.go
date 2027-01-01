// Command assistant drafts replies to customers for the agents to review, see
// docs/ai.md. The eval subcommand measures the search and the drafts:
//
//	assistant eval retrieval [--questions file]
//	assistant eval answers [--questions file] [--limit n] [--out file]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"support-inbox/backend/internal/app"
	"support-inbox/backend/internal/assistant"
	"support-inbox/backend/internal/config"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/database"
	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/embeddings"
	"support-inbox/backend/internal/evals"
	"support-inbox/backend/internal/gemini"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/knowledge"
	"support-inbox/backend/internal/metrics"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/ticket"
	documents "support-inbox/backend/knowledge"
)

func main() {
	app.Main(map[string]app.Command{"": run, "eval": eval})
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadAssistant(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	pool, mongoDB, closeDB, err := database.Connect(ctx, cfg.DatabaseURL, cfg.MongoURI, cfg.MongoDatabase)
	if err != nil {
		return err
	}
	defer closeDB()
	rdb, err := database.NewRedis(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer rdb.Close()

	store, err := openKnowledge(ctx, pool, cfg.Embeddings, logger)
	if err != nil {
		return err
	}
	var agent *assistant.Agent
	if cfg.AI.GeminiAPIKey == "" {
		logger.Info("GEMINI_API_KEY is not set, AI drafts are off")
	} else if agent, err = newAgent(ctx, cfg.AI, store); err != nil {
		return err
	}
	metrics.Pool(pool)
	drafts := draft.NewRepo(pool)
	metrics.DraftOutcomes(drafts, logger)
	loop := assistant.NewLoop(drafts, ticket.NewRepo(pool), conversation.NewRepo(mongoDB),
		realtime.NewPublisher(rdb, realtime.Channel, logger), agent, assistant.DefaultTiming, logger)

	// Gemini and Ollama are not part of readyz: without them the process still runs.
	mux := http.NewServeMux()
	app.Health(mux, logger, pool.Ping,
		func(ctx context.Context) error { return mongoDB.Client().Ping(ctx, nil) })
	mux.HandleFunc("/", app.NotFound)

	ctx, cancel := context.WithCancel(ctx)
	var running sync.WaitGroup
	running.Go(func() { store.Backfill(ctx) })
	running.Go(func() { loop.Run(ctx) })
	// Wait for both before the deferred calls close the databases.
	defer func() {
		cancel()
		running.Wait()
	}()

	return app.Serve(ctx, cfg.HTTPAddr, httpx.Wrap(httpx.Measure(mux), logger), logger)
}

// openKnowledge makes the document index match the documents built into this binary.
func openKnowledge(ctx context.Context, pool *pgxpool.Pool, cfg config.Embeddings, logger *slog.Logger) (*knowledge.Store, error) {
	store := knowledge.New(pool, embeddings.New(cfg.URL, cfg.Model), logger)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := store.Sync(ctx, documents.FS); err != nil {
		return nil, fmt.Errorf("sync documents: %w", err)
	}
	return store, nil
}

func newAgent(ctx context.Context, cfg config.AI, store *knowledge.Store) (*assistant.Agent, error) {
	model, err := gemini.New(ctx, gemini.Config{APIKey: cfg.GeminiAPIKey, Model: cfg.GeminiModel})
	if err != nil {
		return nil, err
	}
	return assistant.NewAgent(model, store, assistant.NewLimiter(cfg.RPM)), nil
}

func eval(ctx context.Context, logger *slog.Logger) error {
	usage := errors.New("usage: assistant eval retrieval|answers [--questions file] [--limit n] [--out file]")
	if len(os.Args) < 3 {
		return usage
	}
	what := os.Args[2]
	flags := flag.NewFlagSet("eval "+what, flag.ContinueOnError)
	path := flags.String("questions", "evals/questions.json", "questions file")
	var opts evals.AnswerOptions
	switch what {
	case "retrieval":
	case "answers":
		flags.IntVar(&opts.Limit, "limit", 0, "run only the first n questions")
		flags.StringVar(&opts.Out, "out", "", "results file; questions already in it are not run again")
		opts.RetryWait = 30 * time.Second
	default:
		return usage
	}
	if err := flags.Parse(os.Args[3:]); err != nil {
		return err
	}

	databaseURL, ai, embedding, err := config.LoadEval(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if what == "answers" && ai.GeminiAPIKey == "" {
		return errors.New("eval answers needs GEMINI_API_KEY")
	}
	questions, err := evals.LoadQuestions(*path)
	if err != nil {
		return err
	}
	connectCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	pool, err := database.ConnectPostgres(connectCtx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	store, err := openKnowledge(ctx, pool, embedding, logger)
	if err != nil {
		return err
	}

	if what == "retrieval" {
		if err := store.EmbedPending(ctx); err != nil {
			return fmt.Errorf("compute embeddings, is Ollama running? %w", err)
		}
		queryOf := func(q evals.Question) string { return assistant.Query(evals.Conversation(q).Messages) }
		return evals.Retrieval(ctx, store, questions, queryOf, os.Stdout)
	}
	// Without Ollama the agent searches by keyword, and the numbers say less.
	if err := store.EmbedPending(ctx); err != nil {
		logger.Warn("searching by keyword only", "error", err)
	}
	agent, err := newAgent(ctx, ai, store)
	if err != nil {
		return err
	}
	return evals.Answers(ctx, agent, questions, opts, os.Stdout)
}
