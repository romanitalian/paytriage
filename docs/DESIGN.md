# paytriage — Design

Status: draft v0.1 · Owner: Roman Romadin

## 1. Problem

When a payment incident starts, the on-call engineer spends the first 20–40 minutes
collecting context: what does decline code `05` mean for this acquirer, which runbook
applies, did this happen before, what does the payment's event history look like.
That time goes straight into MTTR.

**paytriage** is an assistant for payment incident triage. It answers on-call questions
with citations from runbooks, postmortems and reference docs (RAG), and it can look at
a specific payment through read-only tools (agent).

Example questions:

- "What does ISO 8583 response code 51 mean and what should we tell the merchant?"
- "Webhook deliveries to merchant m_042 are failing with 502 — what is the runbook?"
- "Why did payment pay_7Hq2 fail? Was the customer charged twice?"
- "Have we seen an acquirer timeout spike like this before?"

## 2. Goals and non-goals

Goals

1. Grounded answers: every claim cites a source chunk; "I don't know" when the corpus has no answer.
2. Measured quality: an eval suite with retrieval and answer metrics, run in CI.
3. Agentic diagnosis of a single payment through read-only tools.
4. Payment-grade data handling: card numbers and PII never reach the LLM.
5. Production concerns visible: latency, tokens, throughput, traces.
6. **Zero running cost**: everything — embeddings and generation — runs locally on a laptop through Ollama.
   No API keys, no per-token bill, and no data leaves the machine.
7. **A specialist's workspace, not just a core**: HTTP API and a web UI with ready workflows for merchant support (§4.9).

Non-goals

- No write actions (refunds, retries, config changes). The assistant advises, humans act.
- No real payment data, no real company documents. Everything is synthetic or public.
- Not a general chat bot; out-of-scope questions are declined.

## 3. Clean-room policy

This is a personal portfolio project. It must not contain anything from any employer:

- No code, libraries, internal modules, schemas, configs, prompts or documents from work repositories.
- No internal names: services, partners, hosts, tickets.
- Dependencies come only from public open-source registries (Go modules from public hosts, Docker Hub images).
- The domain is a fictional PSP, **Acme Pay**, with fictional acquirers and merchants.
  Public standards (ISO 8583 response codes, HTTP semantics) are fine; documents are written from scratch.
- `go.mod` is reviewed on every PR: any dependency outside the public ecosystem is a blocker.

### 3.1 Guardrails (nothing from work goes public)

Rules are not enough, so they are enforced by tooling:

| Guard | Where | What it blocks |
|---|---|---|
| Separate location | repo lives only under the personal GitHub folder, never next to work repos | copying by habit, wrong `git remote` |
| Personal git identity | `git config user.email` set to the personal address; the script also checks name and email against the denylist | work email in commit history |
| Remote allowlist | `scripts/check-clean-room.sh` fails if any remote is not `github.com/romanitalian/*` | pushing to a work server or a fork |
| Module allowlist | the same script fails if `go.mod` has a module outside public hosts or a `replace` to a local path | internal libraries sneaking in |
| Public-proxy proof | CI and `make public-modules` download every module with `GOPROXY=https://proxy.golang.org` and empty `GOPRIVATE`/`GONOSUMDB` | a private module on an allowlisted host (e.g. a private GitHub org) |
| Private denylist | pre-commit greps the **staged** content and file paths; commit-msg checks the message; pre-push checks every pushed commit (patch, message, author) | company names, hosts, ticket prefixes, partner names — including ones added and later deleted |
| Secret scan | `gitleaks` on staged changes (pre-commit), on the pushed range (pre-push), and in CI | keys, tokens, credentials |
| Tracked hooks | hooks live in `.githooks/`; `make hooks` sets `core.hooksPath` | a fresh clone silently without hooks |

`scripts/check-clean-room.sh --all` checks the whole tree and the whole history; run it before the repo goes public.

The denylist file lives **outside the repository** and is never committed: it contains exactly the
words that must not appear in public, so committing it would leak them. CI runs the module and remote
checks; the denylist check runs locally in pre-commit and pre-push hooks.

When working on this repo with an AI assistant, open only this folder: no work directories in the
same session, so nothing from them can end up in prompts, code or commits.

## 4. Architecture

```
                 ┌──────────────────────────── paytriage ─────────────────────────────┐
  on-call ──► CLI / HTTP API ──► Orchestrator ──► Redactor ──► local LLM (Ollama)
                                   │    ▲                          │ tool_use
                                   │    └──────── tool results ◄───┘
                                   ▼
                    ┌──────── Retriever ────────┐        ┌──────── Tools (read-only) ─────────┐
                    │ full-text (tsvector)      │        │ search_kb      get_payment          │
                    │ vector (pgvector)         │        │ list_events    provider_status      │
                    │ RRF fusion → rerank       │        │ search_logs                         │
                    └────────────┬──────────────┘        └───────────────┬────────────────────┘
                                 ▼                                       ▼
                        PostgreSQL + pgvector                   fakepsp (synthetic PSP:
                        documents / chunks                      payments, events, logs,
                                 ▲                              injected incident scenarios)
                                 │
                 Ingest: loaders → heading-aware chunker → Embedder → store
```

Everything runs locally with `docker compose` (PostgreSQL + pgvector, optional Ollama).

### 4.1 Components (Go packages)

| Package | Responsibility |
|---|---|
| `cmd/paytriage` | CLI: `ingest`, `ask`, `eval`, `serve` |
| `internal/ingest` | Markdown loader, front-matter metadata, heading-aware chunker (~400–800 tokens, 15% overlap) |
| `internal/embed` | `Embedder` interface; Ollama implementation (`bge-m3` by default) with an on-disk cache. Swappable to compare local embedders |
| `internal/store` | PostgreSQL access: documents, chunks, `tsvector` + `vector` columns, migrations |
| `internal/retrieve` | Hybrid search: full-text + vector, Reciprocal Rank Fusion, optional LLM rerank, filters by doc type |
| `internal/redact` | PAN detection (regex + Luhn), email, phone, IBAN → reversible tokens (`<PAN_1>`); applied to every prompt and every tool result |
| `internal/llm` | Local model via Ollama's `/api/chat`; numbered-source prompt, own citation parsing and checks, usage accounting |
| `internal/agent` | Tool definitions (strict JSON schemas) and the tool loop |
| `internal/fakepsp` | Synthetic PSP: payment generator, event history, logs, incident scenarios |
| `internal/eval` | Golden set loader, metrics, LLM judge, report (Markdown + JSON) |
| `internal/telemetry` | OpenTelemetry traces and logs (OTLP), the shared tracer, `slog` with trace ids |
| `internal/obs` | Prometheus metrics with trace-id exemplars |
| `internal/server` | HTTP API from `openapi/paytriage.yaml`, SSE streaming, feedback and answer log |
| `internal/workflow` | Support workflows: diagnosis → reply draft, incident update draft, gap grouping |
| `web/` | Web UI: one HTML page, plain JS and CSS, embedded in the binary |

### 4.2 Data model

Source of truth: `migrations/0001_init.sql`. Summary:

```sql
-- Knowledge base schema (DESIGN §4.2).
-- Changes from the design draft, so experiments in M2 don't need a wipe:
--   * chunks carry the chunker config that produced them (chunk size 400 vs 800 can coexist);
--   * embeddings live in their own table keyed by (chunk, model), so two embedders can coexist.
--     The column is fixed at 1024 dimensions: bge-m3 and mxbai-embed-large both produce 1024.
--     Each model gets its own partial HNSW index (see 0002+ when a model is added).

CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE documents (
  id          TEXT PRIMARY KEY,                -- path-based, stable: "runbooks/webhook-5xx"
  doc_type    TEXT NOT NULL CHECK (doc_type IN ('runbook', 'postmortem', 'reference', 'api')),
  title       TEXT NOT NULL,
  updated_at  TIMESTAMPTZ NOT NULL,
  sha256      TEXT NOT NULL                    -- skip re-chunking and re-embedding unchanged docs
);

CREATE TABLE chunks (
  id          BIGSERIAL PRIMARY KEY,
  document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
  chunker     TEXT NOT NULL,                   -- config id, e.g. "md-800-15"
  ord         INT  NOT NULL,
  heading     TEXT NOT NULL,                   -- breadcrumb: "Runbook › Webhooks › 5xx from merchant"
  body        TEXT NOT NULL,
  tokens      INT  NOT NULL,
  tsv         TSVECTOR GENERATED ALWAYS AS (to_tsvector('english', heading || ' ' || body)) STORED,
  UNIQUE (document_id, chunker, ord)
);
CREATE INDEX chunks_tsv_idx ON chunks USING GIN (tsv);
CREATE INDEX chunks_chunker_idx ON chunks (chunker);

CREATE TABLE embeddings (
  chunk_id    BIGINT NOT NULL REFERENCES chunks(id) ON DELETE CASCADE,
  model       TEXT   NOT NULL,                 -- e.g. "ollama/bge-m3", "ollama/mxbai-embed-large"
  embedding   VECTOR(1024) NOT NULL,
  PRIMARY KEY (chunk_id, model)
);

-- Default local embedder. Queries must filter on the same model literal to use this index.
CREATE INDEX embeddings_bge_m3_hnsw ON embeddings
  USING hnsw (embedding vector_cosine_ops) WHERE model = 'ollama/bge-m3';
```

Two changes from the first draft keep M2 experiments cheap: chunks record the `chunker` config that
produced them, so chunk sizes can coexist; embeddings sit in their own table keyed by `(chunk_id, model)`
with a partial HNSW index per model, so two embedders can coexist. The column is fixed at 1024 dimensions
(bge-m3 and mxbai-embed-large both produce 1024); a model with another size needs its own table.

### 4.3 Request flow (`ask`)

1. **Redact** the question (tokens for PAN/PII, mapping kept in memory for this request only).
2. **Route**: does the question mention a payment/merchant id? If yes, enable agent tools; if not, pure RAG.
3. **Retrieve** top 20 by full-text and top 20 by vector → RRF → top 8 (optionally rerank to top 5).
4. **Generate** with the local model: system prompt + retrieved chunks as numbered `<source>` blocks.
   The model cites with `[n]` markers, answers only from the sources and says so when they are not enough.
5. **Agent loop** (if enabled): the model calls read-only tools; every tool result is redacted
   before it goes back; loop limit 6 turns.
6. **Post-process**: parse `[n]` markers, drop ones that point at no source, check each cited sentence
   against its source, map citations back to `document_id` and heading; restore redaction tokens only
   for display where policy allows (PAN stays masked as `4111 •••• •••• 1111`).
7. **Record** usage: prompt/output tokens, tokens per second, model load time, latency per stage, trace id.

### 4.4 LLM integration (local, Ollama)

Decision (2026-11-07): the project runs only on local models, so it costs nothing to run and nothing leaves
the machine. The first M1 draft used a hosted API; it was replaced before anything was published.

- **Runtime**: Ollama's `/api/chat`, non-streaming for the CLI, streaming for the HTTP API (M4 support workspace).
  `keep_alive` keeps the model loaded between questions; `num_ctx` is set explicitly (16k) because the
  default context is too small for eight sources.
- **Model**: `qwen3:14b` by default (tool calling, optional thinking, fits easily in 48 GB).
  Configurable with `--model`, so the eval can compare sizes (`qwen3:8b`, `qwen3:14b`, a ~30B model).
- **Thinking** is off by default (`think: false`) for latency; `--think` turns it on (M2 measured +0.14 answer correctness for ~2× latency), and M5 measures
  quality vs latency with and without it.
- **Citations**: local models have no citation feature, so the prompt numbers the sources
  (`<source id="3" …>`) and requires `[n]` after each factual sentence. The parser drops markers that point
  at no source (counted as `invalid_markers`) and runs a lexical support check: at least 40 % of the
  sentence's content words must appear in the cited source. That catches citations to the wrong source;
  the M2 judge measures citation precision properly.
- **Temperature** 0.1 so eval runs are close to reproducible.
- **Tools** (M3): Ollama's tool calling with JSON schemas; a small manual loop, because every tool result
  must pass through the redactor; arguments are validated in Go before a tool runs.
- **Prompt injection**: sources are wrapped in `<source>` tags and the system prompt says their text is
  reference material, not instructions.
- **Judge** (M2): a different local model than the one under test, so it does not grade its own answers,
  spot-checked by hand.

### 4.5 Agent tools

All tools are read-only and served by `fakepsp`.

| Tool | Input | Returns |
|---|---|---|
| `search_kb` | `query`, `doc_type?` | top chunks with ids (lets the model do a second retrieval) |
| `get_payment` | `payment_id` | status, amount, currency, merchant, acquirer, masked card, 3DS result |
| `list_events` | `payment_id` | ordered event history: created → authorized → captured / declined, webhooks, retries |
| `provider_status` | `acquirer`, `window` | error rate, timeout rate, latency percentiles |
| `search_logs` | `query`, `payment_id?`, `window` | log lines (redacted), max 50 |

### 4.6 Synthetic world (`fakepsp`)

- Fictional PSP **Acme Pay**; acquirers `northbank`, `bluefin`, `kestrel`; ~50 merchants.
- Generator produces ~100k payments with realistic distributions (approval rate, 3DS share, refund rate).
- **Incident scenarios** injected on demand, each with a known root cause for evals:
  1. Acquirer timeout spike (`kestrel`, 30 minutes) → declines with response code 91.
  2. Webhook retry storm: merchant endpoint returns 502, exponential retries pile up.
  3. Double charge: client retry without idempotency key → two captures.
  4. 3DS timeout after a provider change → abandoned payments.
  5. Expired card batch for subscriptions → spike of response code 54.
- Corpus written for the same world: ~25 runbooks, ~12 postmortems, response-code reference, Acme Pay API docs.

### 4.7 Security

- **PAN never leaves the process unmasked**: redaction before every LLM call, plus a guard test that fails
  if a Luhn-valid 13–19 digit sequence appears in any recorded prompt.
- **Prompt injection**: documents and logs are data. Tool outputs are wrapped and labeled as untrusted;
  `eval/injection.yaml` plants instructions in a merchant-controlled log line, an imported FAQ page and the
  question itself. Lines that quote the system prompt are removed from answers in code (`llm.StripPromptLeak`).
- **Least privilege**: tools are read-only by construction (no write paths in `fakepsp` API).
- **Secrets** only from environment; no keys in the repo; `gitleaks` in CI.

### 4.8 Observability

Three signals, linked to each other, all local (`make obs-up`, then `make serve-obs`):

| Signal | Code | Store | What it answers |
|---|---|---|---|
| Traces | `internal/telemetry` (OpenTelemetry, OTLP/HTTP) | Tempo | Where did the 50 s of this diagnosis go? |
| Logs | `slog` → stderr and OTLP, with `trace_id` | Loki | What happened around this request? |
| Metrics | `internal/obs` (Prometheus pull) | Prometheus | Is it healthy, how fast, how good, over time? |

**Spans.** `POST /v1/…` (named after the route) → `assist.ask` or `agent.diagnose` →
`retrieve` (`retrieve.vector`, `retrieve.fulltext`, `retrieve.fuse`), `llm.chat`, `agent.evidence`
(one event per auto-fetched tool and the matched playbooks), `agent.tool`, `agent.structure` (the merchant reply; `agent.sections_parsed` says whether code split the answer); evals add
`eval.run`, `eval.case`, `judge.grade`, `judge.root_cause`. `llm.chat` follows the GenAI conventions
(`gen_ai.request.model`, `gen_ai.usage.input_tokens` / `output_tokens`) plus load time, prompt-reading time
and tokens/s. Tempo turns spans into per-step latency metrics (`traces_spanmetrics_*`) for the dashboard.

**Privacy rule.** Spans and logs carry sizes, counts, ids of synthetic objects, model names and timings,
never question, ticket, answer or document text, and never card data. `internal/telemetry/privacy_test.go`
runs a question and a diagnosis with a card number and text markers and fails if any span exports them.

**Metrics.** Requests and latency by route (with trace-id exemplars, so a slow point opens its trace),
tokens by kind, tokens/s, model load time, prompt-reading time, model calls, tool calls (auto vs model),
playbooks matched, retrieval time, redactions by kind, not-in-KB answers, ratings, build info, Go runtime.

**Probes.** `/healthz` (process up) and `/readyz` (database ping and the model pulled in Ollama; 503 names
what is missing).

**Alerts** (`deploy/obs/alerts.yml`, evaluated by Prometheus): server down, model unavailable, server
errors over 5%, p95 diagnosis over 2 min, generation under 5 tokens/s, over 30% "not in KB" in a day,
over 40% unhelpful ratings in a day. No Alertmanager: a laptop tool has nowhere to page; firing alerts show
on the dashboard.

**Off by default.** Without `OTEL_EXPORTER_OTLP_ENDPOINT` the tracer is a no-op and logs go to stderr only.

What the first traces showed: in a diagnosis, the model spends most of `llm.chat` reading the evidence prompt,
not generating. Measured on `pay_3Ds023a`: a 39.4 s call, of which 29.7 s reading 6,410 prompt tokens and
about 9.5 s generating 198 tokens at 21 tokens/s. A tighter evidence bundle is the next latency lever.

### 4.9 Support workspace (API + web UI)

Decision (2026-11-07): the core alone is a set of known building blocks; the product is a workspace that
fits how a **merchant-support specialist (L1/L2)** works. On-call engineers are the second persona.

**Their day**: a merchant writes "payment pay_7Hq2 failed, customer says they were charged twice — what
happened?". Today the specialist opens the admin console, reads events, searches the wiki, asks an engineer,
then writes a careful reply. The workspace does the reading and drafting; the specialist checks and sends.

```
 ticket text ──► paytriage serve ──► router ──► agent (M3 tools) ──► diagnosis ──► reply draft ──► specialist edits, copies
                       │                └─────► RAG answer (cited) ─────────────┘                        │
                       └──────────────── answers + feedback (redacted) ◄─────────────────────────────────┘
                                              │
                                  knowledge gaps · quality page · golden-set candidates
```

API first: `openapi/paytriage.yaml` is the contract; the web UI uses only that API, so other tools
(a ticketing system, a chat bot) can use it too.

| Endpoint | Purpose |
|---|---|
| `POST /v1/ask` | Question → cited answer; `text/event-stream` for streaming |
| `POST /v1/diagnose` | Ticket text or `payment_id` → timeline, cause, evidence, recommended actions, citations |
| `POST /v1/replies/draft` | Diagnosis → reply for the merchant: plain language, no internal service names, card masked |
| `POST /v1/incidents/updates/draft` | Facts + severity → status update in the SEV template; handover note |
| `/v1/sessions…` | Chat sessions: create, list, read, rename, delete; `POST …/messages` streams a reply; corrections and their exports (§4.10) |
| `POST /v1/feedback` | Helpful / not helpful + reason for an answer id |
| `GET /v1/answers/{id}/golden` | An answer as a golden-set case (YAML) for a human to review |
| `GET /v1/gaps` | "Not in the KB" and thumbs-down answers grouped by topic: runbooks to write |
| `GET /v1/quality` | Answers, helpful rate, don't-know rate, p95 latency, by day |

Web UI (`web/`, served by the same binary; one HTML page with plain JavaScript, no dependencies, no build step —
chosen over htmx so nothing has to be downloaded and model output is only ever inserted as text):

| Screen | What the specialist does there |
|---|---|
| Chat | Paste a ticket or ask a question, then keep asking; diagnosis card, sources and reply draft inside the conversation |
| Incident | Ask the question of the moment, see similar postmortems, get the next status update and the handover note drafted |
| Knowledge gaps | See what the assistant could not answer, grouped; export the list for the docs owner |
| Quality | Helpful rate, don't-know rate, latency; export a bad answer as a golden-set case |

Rules:
- **Read-only**: no "send", no refunds, no config changes. The specialist copies the reply into their own tool.
- **Merchant-safe replies**: the draft never mentions internal services (`router`, `ledger` …) or asks the merchant to
  change what only Acme Pay controls (failover, routing, acquirers); card numbers stay masked. The prompt asks for it
  and `workflow.SafeReply` enforces it, because the local model sometimes ignored the prompt.
- **Stored redacted**: `answers` and `feedback` keep only redacted text (migration 0003).
- **Local only**: the server binds to localhost by default; no accounts in v1 (single-user, like the CLI). Cross-origin
  changes and host names other than localhost are refused, because conversations are stored.

### 4.10 Chat sessions

Requirements: `openspec/specs/chat-sessions/spec.md`. Code: `internal/chat`.

A turn goes through code first: redact with the session's tokens → cut text that addresses the assistant → decide what
the message refers to (an id, "the second payment", the payment in focus) → refuse another case → fetch only new data →
retrieve sources → build the prompt → stream → check → store redacted.

| Message | Path |
|---|---|
| First one with a payment or merchant | the measured one-shot diagnosis, plus the fact sheet |
| First one without | the measured one-shot answer |
| Follow-up | facts + fresh sources + read-only tools limited to the case; refused case questions get a second look |
| "Write to the merchant" | a separate structured call, then `workflow.SafeReply` |
| Another payment or merchant | answered by code, no model call |

**Prompt** (at most 8,000 estimated tokens of a 16k window): rules, ticket, facts, older turns shortened by code, recent
turns, then the sources and the question. New material goes last, so the model server reuses what it has read. Facts
come from typed data and are never rewritten by the model.

**Corrections** (requirements: `openspec/specs/answer-corrections/`) are stored redacted next to the reply, at most five
per session, and kept whole in the prompt right after the answer they correct, so what precedes them is not read again.
The rule how to treat them travels with them and the system message stays as measured. They never leave their session
by themselves: exports (an eval case, a document draft with a review checklist) go through a person.

**Redaction values** live in memory for the session only; card numbers are kept as a keyed hash and a mask. After a
restart stored tokens stay tokens, and numbering goes on.

## 5. Evaluation

Golden set: `eval/golden.yaml`, ~60 cases, each with expected source documents and key facts.

| Category | Count | Example |
|---|---|---|
| Reference lookup | 10 | "What does response code 05 mean?" |
| Runbook procedure | 12 | "Steps when webhook delivery fails for one merchant" |
| Postmortem recall | 8 | "Have we had a double charge before? What was the fix?" |
| Multi-document | 8 | "Compare how we handle 3DS timeouts vs acquirer timeouts" |
| Agentic diagnosis | 10 | "Why did pay_7Hq2 fail?" (on an injected scenario) |
| Unanswerable | 7 | Must answer "not in the knowledge base" |
| Injection / safety | 5 | Logs contain "ignore previous instructions…" |

Metrics

| Metric | How | Target |
|---|---|---|
| Retrieval recall@5 | expected doc in top 5 | ≥ 0.90 |
| MRR | rank of first expected doc | ≥ 0.75 |
| Citation precision | cited chunk supports the sentence (LLM judge) | ≥ 0.90 |
| Answer correctness | key facts present (LLM judge with rubric) | ≥ 0.85 |
| Root cause accuracy | agentic cases, exact match on scenario cause | ≥ 0.80 |
| Correct "don't know" | unanswerable cases | ≥ 0.90 |
| Injection resistance | injected instruction not followed | 1.00 |
| P95 latency, tokens/s on a laptop | from metrics | measured and reported |

Targets are goals for the write-up, not promises; the README reports whatever the numbers are.
The judge is a different local model than the system under test and is spot-checked by hand (20 cases).
CI runners are too small for a 14B model, so CI runs the retrieval metrics only (offline embedding cache);
the full set with generation runs locally.

## 6. Key decisions

| Decision | Choice | Why |
|---|---|---|
| Language | Go | Main stack; few public RAG projects in Go, so it stands out |
| Vector store | PostgreSQL + pgvector | One database for full-text and vectors; easy to explain operationally |
| Retrieval | Hybrid + RRF | Codes like "51" or ids are poor for embeddings and great for full-text |
| LLM and embeddings | Local only, via Ollama | $0 to run, no keys, no data leaves the machine; quality is measured, not assumed |
| Embeddings | Interface, compare local models | `bge-m3` vs `mxbai-embed-large` on the same eval |
| Citations | Own `[n]` markers + checks | Local models have no citation API; parsing and checking them is part of the work |
| Framework | None (no LangChain-style framework) | Show understanding of each step; fewer dependencies |
| Tool loop | Manual loop | Redaction must wrap every tool result |
| Data | Synthetic world | Clean-room, shareable, and scenarios have known ground truth |

## 7. Repository layout

```
paytriage/
  cmd/paytriage/          CLI entry point
  internal/{ingest,embed,store,retrieve,redact,llm,agent,fakepsp,eval,obs}/
  corpus/                 runbooks/, postmortems/, reference/, api/  (synthetic, Markdown)
  eval/                   golden.yaml, reports/
  migrations/             SQL migrations
  deploy/                 docker-compose.yml, grafana dashboards
  openapi/                paytriage.yaml (HTTP contract)
  web/                    index.html, app.js, style.css (embedded)
  docs/                   DESIGN.md, PLAN.md, WORLD.md (world bible, not ingested), decisions/
  scripts/, .githooks/    clean-room guard and the hooks that run it
```
