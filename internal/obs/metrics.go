// Package obs holds the Prometheus metrics for the HTTP API, the local model and the agent (DESIGN §4.8).
// Traces and logs are in package telemetry; HTTP latency carries the trace id as an exemplar, so a slow
// bucket in Grafana opens the trace behind it.
package obs

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"go.opentelemetry.io/otel/trace"

	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/redact"
)

// Metrics is one registry with the paytriage collectors.
type Metrics struct {
	Registry *prometheus.Registry

	requests     *prometheus.CounterVec
	duration     *prometheus.HistogramVec
	tokens       *prometheus.CounterVec
	tokensPerSec *prometheus.HistogramVec
	modelLoad    *prometheus.HistogramVec
	promptTime   *prometheus.HistogramVec
	modelCalls   *prometheus.CounterVec
	toolCalls    *prometheus.CounterVec
	notFound     prometheus.Counter
	feedback     *prometheus.CounterVec
	retrieval    prometheus.Histogram
	redactions   *prometheus.CounterVec
	playbooks    *prometheus.CounterVec
	chatTurns    *prometheus.CounterVec
	chatTime     *prometheus.HistogramVec
	chatContext  prometheus.Histogram
	chatShort    prometheus.Counter
}

// New registers the collectors (plus Go runtime and process metrics) on a fresh registry.
// version labels paytriage_build_info.
func New(version string) *Metrics {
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
		promptTime: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "paytriage_llm_prompt_seconds", Help: "Time the model spent reading the prompt before generating (long evidence prompts dominate).",
			Buckets: []float64{0.1, 0.5, 1, 2, 5, 10, 20, 30, 60}}, []string{"model"}),
		modelCalls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_llm_calls_total", Help: "Calls to the local model."}, []string{"model"}),
		toolCalls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_agent_tool_calls_total", Help: "Agent tool calls; auto = fetched by code before the loop."}, []string{"tool", "auto"}),
		notFound: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "paytriage_answers_not_found_total", Help: `Answers that said "not in the knowledge base".`}),
		feedback: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_feedback_total", Help: "Answer ratings."}, []string{"helpful"}),
		retrieval: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "paytriage_retrieval_duration_seconds", Help: "Knowledge-base retrieval time per question (embedding + search + fusion).",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5}}),
		redactions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_redactions_total", Help: "Values replaced by tokens before the model saw them, by kind."}, []string{"kind"}),
		playbooks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "paytriage_agent_playbooks_total", Help: "Symptom playbooks that matched a diagnosis."}, []string{"playbook"}),
	}
	m.chatTurns = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "paytriage_chat_turns_total", Help: "Chat replies by kind and status."}, []string{"kind", "status"})
	m.chatTime = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "paytriage_chat_turn_seconds", Help: "Time to answer a chat message, by kind of reply.",
		Buckets: []float64{0.1, 1, 5, 10, 15, 20, 30, 45, 60, 90, 120, 180}}, []string{"kind"})
	m.chatContext = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name: "paytriage_chat_context_tokens", Help: "Estimated prompt size of a follow-up.",
		Buckets: []float64{1000, 2000, 3000, 4000, 5000, 6000, 7000, 8000}})
	m.chatShort = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "paytriage_chat_shortened_total", Help: "Follow-ups whose older turns were shortened."})
	m.Registry.MustRegister(m.chatTurns, m.chatTime, m.chatContext, m.chatShort)
	build := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "paytriage_build_info", Help: "Always 1; labels carry the build."}, []string{"version"})
	build.WithLabelValues(version).Set(1)
	m.Registry.MustRegister(m.requests, m.duration, m.tokens, m.tokensPerSec, m.modelLoad, m.promptTime, m.modelCalls,
		m.toolCalls, m.notFound, m.feedback, m.retrieval, m.redactions, m.playbooks, build,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return m
}

// ChatTurn records one chat reply. contextTokens is 0 for replies that did not build a follow-up prompt.
func (m *Metrics) ChatTurn(kind, status string, took time.Duration, contextTokens int, shortened bool) {
	m.chatTurns.WithLabelValues(kind, status).Inc()
	m.chatTime.WithLabelValues(kind).Observe(took.Seconds())
	if contextTokens > 0 {
		m.chatContext.Observe(float64(contextTokens))
	}
	if shortened {
		m.chatShort.Inc()
	}
}

// Retrieval records one retrieval.
func (m *Metrics) Retrieval(d time.Duration) {
	if d > 0 {
		m.retrieval.Observe(d.Seconds())
	}
}

// Redactions adds a request's redaction counts.
func (m *Metrics) Redactions(counts map[redact.Kind]int) {
	for k, n := range counts {
		m.redactions.WithLabelValues(string(k)).Add(float64(n))
	}
}

// Playbooks records the playbooks that matched one diagnosis.
func (m *Metrics) Playbooks(names []string) {
	for _, n := range names {
		m.playbooks.WithLabelValues(n).Inc()
	}
}

// Handler serves /metrics.
func (m *Metrics) Handler() http.Handler {
	// OpenMetrics is what carries exemplars to Prometheus.
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{EnableOpenMetrics: true})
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
	m.promptTime.WithLabelValues(model).Observe(u.PromptTime.Seconds())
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
		obs := m.duration.WithLabelValues(route)
		if sc := trace.SpanContextFromContext(r.Context()); sc.IsSampled() {
			if eo, ok := obs.(prometheus.ExemplarObserver); ok {
				eo.ObserveWithExemplar(time.Since(start).Seconds(), prometheus.Labels{"trace_id": sc.TraceID().String()})
				return
			}
		}
		obs.Observe(time.Since(start).Seconds())
	})
}
