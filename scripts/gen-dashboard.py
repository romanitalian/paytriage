"""Generates the Grafana dashboard. Usage: python3 scripts/gen-dashboard.py deploy/obs/grafana/provisioning/dashboards/paytriage.json"""
import json
import sys

PROM = {"type": "prometheus", "uid": "prometheus"}
TEMPO = {"type": "tempo", "uid": "tempo"}
LOKI = {"type": "loki", "uid": "loki"}
API = 'route=~"[A-Z]+ /v1/.*"'

panels = []
pid = 0
y = 0


def nid():
    global pid
    pid += 1
    return pid


def row(title):
    global y
    panels.append({"type": "row", "title": title, "id": nid(), "collapsed": False,
                   "gridPos": {"h": 1, "w": 24, "x": 0, "y": y}, "panels": []})
    y += 1


def ts(title, targets, x, w, unit="short", h=8, desc="", exemplar=False, stack=False):
    p = {"type": "timeseries", "title": title, "id": nid(), "datasource": PROM, "description": desc,
         "gridPos": {"h": h, "w": w, "x": x, "y": y},
         "fieldConfig": {"defaults": {"unit": unit, "custom": {"lineWidth": 2, "fillOpacity": 10,
                                                                 "stacking": {"mode": "normal" if stack else "none"}}},
                         "overrides": []},
         "options": {"legend": {"displayMode": "list", "placement": "bottom"}, "tooltip": {"mode": "multi"}},
         "targets": [{"datasource": PROM, "expr": e, "legendFormat": l, "refId": chr(65 + i), "exemplar": exemplar}
                     for i, (e, l) in enumerate(targets)]}
    panels.append(p)


def stat(title, expr, x, w, unit="short", h=4, desc="", thresholds=None, legend="", text="value", none=""):
    steps = thresholds or [{"color": "green", "value": None}]
    panels.append({"type": "stat", "title": title, "id": nid(), "datasource": PROM, "description": desc,
                   "gridPos": {"h": h, "w": w, "x": x, "y": y},
                   "fieldConfig": {"defaults": {"unit": unit, "noValue": none, "thresholds": {"mode": "absolute", "steps": steps}},
                                   "overrides": []},
                   "options": {"reduceOptions": {"calcs": ["lastNotNull"]}, "colorMode": "value", "graphMode": "none", "textMode": text},
                   "targets": [{"datasource": PROM, "expr": expr, "legendFormat": legend, "refId": "A", "instant": True}]})


def bars(title, expr, legend, x, w, h=8, desc="", none="none yet"):
    panels.append({"type": "bargauge", "title": title, "id": nid(), "datasource": PROM, "description": desc,
                   "gridPos": {"h": h, "w": w, "x": x, "y": y},
                   "fieldConfig": {"defaults": {"unit": "short", "min": 0, "noValue": none}, "overrides": []},
                   "options": {"orientation": "horizontal", "displayMode": "gradient",
                               "reduceOptions": {"calcs": ["lastNotNull"]}},
                   "targets": [{"datasource": PROM, "expr": expr, "legendFormat": legend, "refId": "A", "instant": True}]})


red = lambda v: [{"color": "green", "value": None}, {"color": "red", "value": v}]

# ---- Service
row("Service")
stat("Up", 'max(up{job="paytriage"})', 0, 3, unit="bool_yes_no",
     thresholds=[{"color": "red", "value": None}, {"color": "green", "value": 1}])
stat("Version", 'max by (version) (paytriage_build_info)', 3, 3, legend="{{version}}", text="name",
     desc="Git revision of the running binary.")
stat("API calls since start", f'sum(paytriage_http_requests_total{{{API}}}) or vector(0)', 6, 4)
stat("Server errors since start", f'sum(paytriage_http_requests_total{{{API},code=~"5..",code!="503"}}) or vector(0)',
     10, 4, thresholds=red(1))
stat("Model unavailable (503)", 'sum(paytriage_http_requests_total{code="503"}) or vector(0)',
     14, 5, thresholds=red(1), desc="The local model or database was down; /readyz names which.")
stat("Firing alerts", 'count(ALERTS{alertstate="firing"}) or vector(0)', 19, 5, thresholds=red(1),
     desc="Rules in deploy/obs/alerts.yml.")
y += 4
ts("API calls per minute by route", [(f'sum by (route) (rate(paytriage_http_requests_total{{{API}}}[$__rate_interval])) * 60', "{{route}}")], 0, 12)
ts("p95 latency by route (dots are traces)",
   [(f'histogram_quantile(0.95, sum by (le, route) (rate(paytriage_http_request_duration_seconds_bucket{{{API}}}[$__rate_interval])))', "{{route}}")],
   12, 12, unit="s", exemplar=True, desc="Exemplar dots carry a trace id: click one to open the trace.")
y += 8

# ---- Chat
row("Chat")
ts("Replies per minute by kind", [('sum by (kind, status) (rate(paytriage_chat_turns_total[$__rate_interval])) * 60', "{{kind}} {{status}}")], 0, 8, stack=True)
ts("p95 time to answer by kind", [('histogram_quantile(0.95, sum by (le, kind) (rate(paytriage_chat_turn_seconds_bucket[$__rate_interval])))', "{{kind}}")], 8, 8, unit="s")
ts("Follow-up prompt size (estimated tokens)", [('histogram_quantile(0.5, sum by (le) (rate(paytriage_chat_context_tokens_bucket[$__rate_interval])))', "p50"),
                                                ('histogram_quantile(0.95, sum by (le) (rate(paytriage_chat_context_tokens_bucket[$__rate_interval])))', "p95")],
   16, 8, desc="The budget is 8,000. Above it older turns are shortened.")
y += 8

# ---- Pipeline
row("Pipeline steps (from traces)")
ts("p95 time per step",
   [('histogram_quantile(0.95, sum by (le, span_name) (rate(traces_spanmetrics_latency_bucket{service="paytriage", span_name!~"[A-Z]+ /.*"}[$__rate_interval])))', "{{span_name}}")],
   0, 12, unit="s", desc="Span metrics generated by Tempo: retrieval, model calls, agent evidence, tools, judge.")
ts("Steps per minute", [('sum by (span_name) (rate(traces_spanmetrics_calls_total{service="paytriage", span_name!~"[A-Z]+ /.*"}[$__rate_interval])) * 60', "{{span_name}}")],
   12, 6)
ts("Retrieval p50 / p95", [('histogram_quantile(0.5, sum by (le) (rate(paytriage_retrieval_duration_seconds_bucket[$__rate_interval])))', "p50"),
                           ('histogram_quantile(0.95, sum by (le) (rate(paytriage_retrieval_duration_seconds_bucket[$__rate_interval])))', "p95")],
   18, 6, unit="s")
y += 8

# ---- Model
row("Local model")
ts("Generation speed (p50)", [('histogram_quantile(0.5, sum by (le, model) (rate(paytriage_llm_generation_tokens_per_second_bucket[$__rate_interval])))', "{{model}}")],
   0, 6, unit="none", desc="Tokens per second. Below 5 for 15 min fires PaytriageSlowGeneration.")
ts("Tokens per minute", [('sum by (kind) (rate(paytriage_llm_tokens_total[$__rate_interval])) * 60', "{{kind}}")], 6, 6, stack=True)
ts("Model load time p95 (cold starts)", [('histogram_quantile(0.95, sum by (le, model) (rate(paytriage_llm_model_load_seconds_bucket[$__rate_interval])))', "{{model}}")],
   12, 6, unit="s", desc="Above a second means the model was evicted and reloaded.")
ts("Prompt reading time p95", [('histogram_quantile(0.95, sum by (le, model) (rate(paytriage_llm_prompt_seconds_bucket[$__rate_interval])))', "{{model}}")],
   18, 6, unit="s", desc="Time before the first output token. Long agent evidence prompts make this the largest share of a diagnosis.")
y += 8

# ---- Agent and quality
row("Agent and answer quality (since server start)")
bars("Tool calls (auto = fetched by code)", 'sum by (tool, auto) (paytriage_agent_tool_calls_total)', "{{tool}} auto={{auto}}", 0, 8)
bars("Symptom playbooks matched", 'sum by (playbook) (paytriage_agent_playbooks_total)', "{{playbook}}", 8, 8)
bars("Values redacted before the model", 'sum by (kind) (paytriage_redactions_total)', "{{kind}}", 16, 8)
y += 8
stat("Not in the knowledge base",
     'sum(paytriage_answers_not_found_total) / clamp_min(sum(paytriage_http_requests_total{route=~"POST /v1/ask.*",code="200"}), 1)',
     0, 6, unit="percentunit", h=5, none="no questions yet",
     thresholds=[{"color": "green", "value": None}, {"color": "orange", "value": 0.2}, {"color": "red", "value": 0.3}],
     desc="Share of questions with no answer in the documents: the Gaps tab lists them.")
stat("Rated helpful",
     'sum(paytriage_feedback_total{helpful="true"}) / clamp_min(sum(paytriage_feedback_total), 1)',
     6, 6, unit="percentunit", h=5, none="no ratings yet",
     thresholds=[{"color": "red", "value": None}, {"color": "orange", "value": 0.6}, {"color": "green", "value": 0.8}])
stat("Ratings", 'sum(paytriage_feedback_total) or vector(0)', 12, 6, h=5)
stat("Diagnoses", 'sum(paytriage_http_requests_total{route="POST /v1/diagnose",code="200"}) or vector(0)', 18, 6, h=5)
y += 5

# ---- Process
row("Process")
ts("Heap in use", [('go_memstats_heap_inuse_bytes{job="paytriage"}', "heap")], 0, 8, unit="bytes")
ts("Goroutines", [('go_goroutines{job="paytriage"}', "goroutines")], 8, 8)
ts("CPU", [('rate(process_cpu_seconds_total{job="paytriage"}[$__rate_interval])', "cores")], 16, 8, unit="none")
y += 8

# ---- Traces and logs
row("Traces and logs")
panels.append({"type": "table", "title": "Recent API traces", "id": nid(), "datasource": TEMPO,
               "gridPos": {"h": 10, "w": 12, "x": 0, "y": y},
               "targets": [{"datasource": TEMPO, "refId": "A", "queryType": "traceql", "limit": 20, "tableType": "traces",
                            "query": '{resource.service.name="paytriage" && span.http.route != nil}'}]})
panels.append({"type": "logs", "title": "Logs (click a trace_id to open the trace)", "id": nid(), "datasource": LOKI,
               "gridPos": {"h": 10, "w": 12, "x": 12, "y": y},
               "options": {"showTime": True, "wrapLogMessage": True, "sortOrder": "Descending"},
               "targets": [{"datasource": LOKI, "refId": "A",
                            "expr": '{service_name="paytriage"} | line_format `{{ .severity_text }} {{ __line__ }}{{ if .route }} {{ .route }} {{ .code }} {{ .ms }} ms{{ end }}{{ if .err }} err={{ .err }}{{ end }}`'}]})

dash = {
    "uid": "paytriage", "title": "paytriage", "tags": ["paytriage"], "timezone": "browser",
    "schemaVersion": 41, "version": 1, "editable": True, "graphTooltip": 1, "refresh": "10s",
    "time": {"from": "now-1h", "to": "now"},
    "description": "Support workspace: API, pipeline steps, local model, agent, answer quality, traces and logs.",
    "panels": panels,
}
json.dump(dash, open(sys.argv[1], "w"), indent=2)
print(len(panels), "panels")
