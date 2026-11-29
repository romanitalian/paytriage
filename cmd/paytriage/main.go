// Command paytriage is the CLI: migrate, ingest, ask, eval, serve.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/romanitalian/paytriage/internal/store"
	"github.com/romanitalian/paytriage/internal/telemetry"
	"github.com/romanitalian/paytriage/migrations"
)

// Local docker-compose throwaway credentials, not a secret.
const defaultDatabaseURL = "postgres://paytriage:paytriage@localhost:55432/paytriage?sslmode=disable" //nolint:gosec // G101: compose-only dev credentials

const usage = `paytriage — on-call assistant for payment incidents

usage:
  paytriage migrate                      apply database migrations
  paytriage ingest [flags]               load corpus/ into the knowledge base
  paytriage ask [flags] "question"       answer with citations; pay_… / m_… → agent with tools
  paytriage eval [flags]                 run a question set (default eval/m1-smoke.yaml)
  paytriage serve [flags]                support workspace: web UI + HTTP API (default http://127.0.0.1:8080)

ask flags:
  --explain         also print every retrieved chunk with its score
  --retrieve-only   no LLM call: show what retrieval finds
  --k N             chunks to retrieve (default 8)
  --model NAME      Ollama model for answers (default qwen3:14b)
  --think           let a thinking model reason first (slower)
  --no-agent        documents only, even when the question names pay_… or m_…

eval flags:
  --set FILE        case file (default eval/m1-smoke.yaml)
  --retrieve-only   score retrieval only
  --min-pass R      fail if the pass rate is below R (0–1)
  --judge MODEL     grading model (default gemma3:12b); --judge= disables it
  plus --k, --model, --think as for ask

serve flags:
  --addr HOST:PORT  listen address (default 127.0.0.1:8080; loopback only unless --allow-remote)
  --retention DAYS  keep chat sessions this long after their last message (default 90; 0 = forever)
  plus --model, --think, --k, --chunk, --retrieval, --embed-model

ingest flags:
  --corpus DIR      corpus root (default corpus)
  --offline         fail on embedding-cache misses instead of calling Ollama

common flags (ingest, ask, eval):
  --chunk N         chunk size in tokens (default 400)
  --retrieval MODE  vector | fulltext | hybrid (default hybrid; ask and eval)
  --embed-model M   bge-m3 (default) | mxbai-embed-large
  --cache DIR       embedding cache (default .cache/embeddings)

env:
  PAYTRIAGE_DATABASE_URL   default ` + defaultDatabaseURL + `
  OLLAMA_HOST              default http://localhost:11434 (embeddings and answers; everything runs locally)
  PAYTRIAGE_LOG=debug      verbose logs
  OTEL_EXPORTER_OTLP_ENDPOINT  e.g. http://localhost:4318: send traces and logs (off when unset; see make obs-up)
`

func main() {
	level := slog.LevelInfo
	if os.Getenv("PAYTRIAGE_LOG") == "debug" {
		level = slog.LevelDebug
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	shutdown, err := telemetry.Setup(ctx, level)
	if err != nil {
		slog.Error("paytriage: telemetry", "err", err)
		os.Exit(1)
	}
	err = run(ctx, os.Args[1:])
	stop()
	flush, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if ferr := shutdown(flush); ferr != nil {
		slog.Warn("paytriage: telemetry flush", "err", ferr)
	}
	cancel()
	if err != nil {
		slog.Error("paytriage", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("no command")
	}
	switch args[0] {
	case "migrate":
		return migrate(ctx)
	case "ingest":
		return runIngest(ctx, args[1:])
	case "ask":
		return runAsk(ctx, args[1:])
	case "eval":
		return runEval(ctx, args[1:])
	case "serve":
		return runServe(ctx, args[1:])
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func databaseURL() string {
	if v := strings.TrimSpace(os.Getenv("PAYTRIAGE_DATABASE_URL")); v != "" {
		return v
	}
	return defaultDatabaseURL
}

func migrate(ctx context.Context) error {
	st, err := store.Open(ctx, databaseURL())
	if err != nil {
		return err
	}
	defer st.Close()

	migs, err := store.LoadMigrations(migrations.FS)
	if err != nil {
		return err
	}
	applied, err := store.Migrate(ctx, st.Pool, migs)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		slog.Info("migrate: up to date", "migrations", len(migs))
		return nil
	}
	slog.Info("migrate: applied", "versions", strings.Join(applied, ","))
	return nil
}
