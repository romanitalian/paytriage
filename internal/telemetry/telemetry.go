// Package telemetry sets up traces and logs (OpenTelemetry, OTLP over HTTP) and gives the rest of the code
// one tracer. Metrics stay in package obs (Prometheus, pull).
//
// Telemetry is off unless OTEL_EXPORTER_OTLP_ENDPOINT is set: then the global tracer is a no-op and logs go
// to stderr only, so nothing leaves the machine and nothing costs time.
//
// Privacy rule for every span and log in this repository: no question, ticket, answer or document text, and
// no card data. Spans carry sizes, counts, ids of synthetic objects, model names and timings. A test in
// internal/telemetry checks this on a full request.
package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

// Name is the instrumentation scope and the service name.
const Name = "paytriage"

// Tracer is the tracer every package uses.
func Tracer() trace.Tracer { return otel.Tracer("github.com/romanitalian/paytriage") }

// Start opens a span; call End on it. A thin wrapper so call sites stay short.
func Start(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return Tracer().Start(ctx, name, trace.WithAttributes(attrs...))
}

// Fail records err on the span and marks it failed. It returns err, for `return telemetry.Fail(span, err)`.
func Fail(span trace.Span, err error) error {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	return err
}

// Version is the VCS revision the binary was built from, or "dev".
func Version() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				return s.Value[:7]
			}
		}
	}
	return "dev"
}

// Enabled reports whether an OTLP endpoint is configured.
func Enabled() bool {
	return strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")) != "" ||
		strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")) != ""
}

// Setup installs the logger and, when an endpoint is configured, the trace and log exporters.
// The returned function flushes and stops them; call it before exit.
func Setup(ctx context.Context, level slog.Level) (func(context.Context) error, error) {
	stderr := WithTraceIDs(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	if !Enabled() {
		slog.SetDefault(slog.New(stderr))
		return func(context.Context) error { return nil }, nil
	}

	res, err := resource.Merge(resource.Default(), resource.NewWithAttributes(semconv.SchemaURL,
		semconv.ServiceName(Name), semconv.ServiceVersion(Version())))
	if err != nil {
		return nil, err
	}
	// Endpoint, headers and timeouts come from the standard OTEL_EXPORTER_OTLP_* variables.
	te, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(te), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))

	le, err := otlploghttp.New(ctx)
	if err != nil {
		return nil, errors.Join(err, tp.Shutdown(ctx))
	}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(le)), sdklog.WithResource(res))
	otel.SetLoggerProvider(lp)

	otlp := &minLevel{Handler: otelslog.NewHandler(Name, otelslog.WithLoggerProvider(lp)), level: level}
	slog.SetDefault(slog.New(slog.NewMultiHandler(stderr, otlp)))

	return func(ctx context.Context) error {
		return errors.Join(tp.Shutdown(ctx), lp.Shutdown(ctx))
	}, nil
}

// minLevel drops records below level (the OTel bridge has no level option of its own).
type minLevel struct {
	slog.Handler
	level slog.Level
}

func (h *minLevel) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= h.level && h.Handler.Enabled(ctx, l)
}

func (h *minLevel) WithAttrs(as []slog.Attr) slog.Handler {
	return &minLevel{Handler: h.Handler.WithAttrs(as), level: h.level}
}

func (h *minLevel) WithGroup(name string) slog.Handler {
	return &minLevel{Handler: h.Handler.WithGroup(name), level: h.level}
}

// WithTraceIDs adds trace_id and span_id to every record logged with a context that carries a span,
// so a log line on stderr leads to its trace.
func WithTraceIDs(h slog.Handler) slog.Handler { return traceIDs{h} }

type traceIDs struct{ slog.Handler }

func (h traceIDs) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

func (h traceIDs) WithAttrs(as []slog.Attr) slog.Handler { return traceIDs{h.Handler.WithAttrs(as)} }
func (h traceIDs) WithGroup(name string) slog.Handler    { return traceIDs{h.Handler.WithGroup(name)} }
