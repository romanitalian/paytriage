// Package obs holds observability: Prometheus metrics for the HTTP API, the local model and the agent
// (DESIGN §4.8). Traces (OpenTelemetry) are a later step.
package obs

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/romanitalian/paytriage/internal/llm"
)

// Metrics is one registry with the paytriage collectors.
type Metrics struct {
	Registry *prometheus.Registry

	requests     *prometheus.CounterVec
	duration     *prometheus.HistogramVec
	tokens       *prometheus.CounterVec
	tokensPerSec *prometheus.HistogramVec
	modelLoad    *prometheus.HistogramVec
	modelCalls   *prometheus.CounterVec
	toolCalls    *prometheus.CounterVec
	notFound     prometheus.Counter
	feedback     *prometheus.CounterVec
}

// New registers the collectors (plus Go runtime and process metrics) on a fresh registry.
func New() *Metrics {
	m := &Metrics{
		Registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_http_requests_total", Help: "HTTP requests by route and status code."}, []string{"route", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "paytriage_http_request_duration_seconds", Help: "HTTP request latency by route.",
			Buckets: []float64{0.05, 0.25, 1, 5, 10, 20, 30, 45, 60, 90, 120, 180}}, []string{"route"}),
		tokens: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_llm_tokens_total", Help: "Tokens processed by the local model, by kind (prompt|output)."}, []string{"model", "kind"}),
		tokensPerSec: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "paytriage_llm_generation_tokens_per_second", Help: "Generation speed per model call.",
			Buckets: []float64{2, 5, 10, 15, 20, 25, 30, 40, 60, 100}}, []string{"model"}),
		modelLoad: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "paytriage_llm_model_load_seconds", Help: "Time Ollama spent loading the model (cold starts).",
			Buckets: []float64{0.01, 0.1, 0.5, 1, 2, 5, 10, 20}}, []string{"model"}),
		modelCalls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_llm_calls_total", Help: "Calls to the local model."}, []string{"model"}),
		toolCalls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_agent_tool_calls_total", Help: "Agent tool calls; auto = fetched by code before the loop."}, []string{"tool", "auto"}),
		notFound: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "paytriage_answers_not_found_total", Help: `Answers that said "not in the knowledge base".`}),
		feedback: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_feedback_total", Help: "Answer ratings."}, []string{"helpful"}),
	}
	m.Registry.MustRegister(m.requests, m.duration, m.tokens, m.tokensPerSec, m.modelLoad, m.modelCalls,
		m.toolCalls, m.notFound, m.feedback,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return m
}

// Handler serves /metrics.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{})
}

// ObserveModel records one model call (wire it to llm.Client.OnUsage).
func (m *Metrics) ObserveModel(model string, u llm.Usage) {
	m.modelCalls.WithLabelValues(model).Inc()
	m.tokens.WithLabelValues(model, "prompt").Add(float64(u.PromptTokens))
	m.tokens.WithLabelValues(model, "output").Add(float64(u.OutputTokens))
	if u.TokensPerSecond > 0 {
		m.tokensPerSec.WithLabelValues(model).Observe(u.TokensPerSecond)
	}
	m.modelLoad.WithLabelValues(model).Observe(u.LoadTime.Seconds())
}

// ToolCall records one agent tool call.
func (m *Metrics) ToolCall(tool string, auto bool) {
	m.toolCalls.WithLabelValues(tool, strconv.FormatBool(auto)).Inc()
}

// NotFound records a "not in the knowledge base" answer.
func (m *Metrics) NotFound() { m.notFound.Inc() }

// Feedback records a rating.
func (m *Metrics) Feedback(helpful bool) {
	m.feedback.WithLabelValues(strconv.FormatBool(helpful)).Inc()
}

type recorder struct {
	http.ResponseWriter
	code int
}

func (r *recorder) WriteHeader(code int) { r.code = code; r.ResponseWriter.WriteHeader(code) }

// Flush keeps server-sent events working through the middleware.
func (r *recorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Middleware counts requests and latency by route pattern (never by raw path, to keep cardinality low).
func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		route := r.Pattern
		if route == "" {
			route = "other"
		}
		m.requests.WithLabelValues(route, strconv.Itoa(rec.code)).Inc()
		m.duration.WithLabelValues(route).Observe(time.Since(start).Seconds())
	})
}
