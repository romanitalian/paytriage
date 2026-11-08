package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/obs"
	"github.com/romanitalian/paytriage/internal/server"
	"github.com/romanitalian/paytriage/internal/store"
	"github.com/romanitalian/paytriage/internal/telemetry"
	"github.com/romanitalian/paytriage/internal/workflow"
	"github.com/romanitalian/paytriage/web"
)

func runServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	var common commonFlags
	common.register(fs)
	var lf llmFlags
	lf.register(fs)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	allowRemote := fs.Bool("allow-remote", false, "allow a non-loopback address (no auth in v1)")
	k := fs.Int("k", 8, "chunks to retrieve")
	if err := fs.Parse(args); err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); !*allowRemote && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("serve: %s is not a loopback address; v1 has no authentication (use --allow-remote to override)", *addr)
	}

	st, err := store.Open(ctx, databaseURL())
	if err != nil {
		return err
	}
	defer st.Close()
	ret, err := common.retriever(st, *k)
	if err != nil {
		return err
	}
	gen := lf.client()
	metrics := obs.New(telemetry.Version())
	gen.OnUsage = metrics.ObserveModel
	psp := newPSP()
	s := &server.Server{
		Asker:     &assist.Assistant{Retriever: ret, LLM: gen},
		Diagnoser: &agent.Agent{LLM: gen, PSP: psp, Retriever: ret},
		Answers:   st,
		Retriever: ret,
		Incident: func(ctx context.Context, facts, sev string) (workflow.IncidentDraft, error) {
			return workflow.DraftIncidentUpdate(ctx, gen, facts, sev)
		},
		PSP:     psp,
		Web:     web.FS,
		Model:   gen.Model,
		Metrics: metrics,
		Ready: func(ctx context.Context) map[string]error {
			return map[string]error{"database": st.Pool.Ping(ctx), "model": gen.Ping(ctx)}
		},
	}
	srv := &http.Server{Addr: *addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()
	slog.Info("serve: support workspace", "url", "http://"+*addr, "model", gen.Model, "version", telemetry.Version(), "telemetry", telemetry.Enabled())
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
