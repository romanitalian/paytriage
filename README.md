<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.png">
    <img src="docs/assets/logo.png" alt="paytriage logo" width="280">
  </picture>
</p>

# paytriage

**A local assistant for payment support: from a merchant's ticket to a cited diagnosis and a reply draft.**

Paste a ticket such as *"Why was pay_7Hq2 declined?"*. paytriage looks up the payment, its events, the logs and
the acquirer's status, reads the matching runbooks and postmortems, and returns:

- the **root cause** and the party that failed (acquirer, Acme Pay, the merchant's systems, the bank, the customer);
- the **evidence**, each point tied to the tool or document it came from;
- **next steps** for support or on-call;
- a **merchant-safe reply**: no internal service names, card numbers masked, nothing that asks the merchant
  to change settings they do not control.

Everything runs on one laptop with local models through Ollama: no API keys, $0 per question, and no data
leaves the machine. All data is synthetic (a fictional PSP called Acme Pay).

## Contents

- [Why](#why)
- [What is inside](#what-is-inside)
- [How it works](#how-it-works)
- [Quick start](#quick-start)
- [Results](#results)
- [Observability](#observability)
- [Safety](#safety)
- [Limitations](#limitations)
- [Repository layout](#repository-layout)
- [Status](#status)

## Why

The first 20–40 minutes of a payment incident usually go to collecting context: which payment, which acquirer,
what the logs say, which runbook applies. L1/L2 merchant support repeats that for every ticket. paytriage does
the lookup and the reading, and leaves the decision to a person, with sources attached.

## What is inside

**Support workspace**: a web UI and an HTTP API ([OpenAPI](openapi/paytriage.yaml)), with four workflows:

| Workflow | Input | Output |
|---|---|---|
| Ticket | merchant's message with a payment or merchant id | root cause, evidence, timeline, actions, reply draft |
| Ask | a question about procedures or codes | answer with `[n]` citations, or "not in the knowledge base" |
| Incident | what on-call knows so far, severity | status update in the SEV template, handover note, similar postmortems |
| Gaps & quality | ratings from the other tabs | unanswered or badly answered questions by topic; quality by day |

Every answer can be rated, and any answer can be exported as a new eval case.

**Core**:

- **Hybrid retrieval**: PostgreSQL full-text search and pgvector, fused with Reciprocal Rank Fusion.
- **Citations checked in code**: `[n]` markers are parsed, unsupported citations get one repair round,
  and the model says "not in the knowledge base" when the documents are silent.
- **Agent with seven read-only tools**: payment, events, merchant, merchant and provider status, logs,
  knowledge-base search. Code fetches the evidence every diagnosis needs before the model starts.
- **Symptom playbooks**: runbook-style rules (for example, a recurring payment declined with code 54 → check
  the card-updater runs) that fetch the data which confirms or rules out the usual cause.
- **Redaction**: card numbers (Luhn), IBANs, emails and phones are replaced by tokens before any text reaches
  the model.
- **Evaluation**: golden set, agent set and injection set, graded by a second local model and spot-checked by hand.
- **Observability**: OpenTelemetry traces and logs, Prometheus metrics and a Grafana dashboard, linked to each
  other (see [Observability](#observability)).

**Stack**: Go 1.26 · PostgreSQL 17 + pgvector · Ollama (`qwen3:14b` answers, `bge-m3` embeddings,
`gemma3:12b` judge) · OpenTelemetry · Tempo · Loki · Prometheus · Grafana · Docker Compose.
Plain JavaScript for the UI, no framework.

## How it works

```mermaid
flowchart LR
    T[Ticket or question] --> R[Redact card data and PII]
    R --> Q{Names a payment<br/>or merchant?}
    Q -- no --> H[Hybrid retrieval<br/>full text + vectors, RRF]
    H --> G[Local model<br/>answer with citations]
    Q -- yes --> E[Evidence bundle<br/>payment, events, logs, merchant]
    E --> P[Symptom playbooks<br/>fetch the decisive data]
    P --> K[Runbooks and postmortems]
    K --> A[Agent loop<br/>read-only tools, max 6 rounds]
    A --> S[Root cause, evidence,<br/>actions, merchant reply]
    G --> C[Check citations,<br/>strip prompt leaks]
    S --> C
    C --> U[Web UI / API]
```

Tool results and documents are passed to the model as untrusted data, never as instructions.
The full design is in [docs/DESIGN.md](docs/DESIGN.md).

## Quick start

Needs Docker, Go 1.26+ and [Ollama](https://ollama.com). About 19 GB of models; 32 GB of RAM is comfortable
(see [Results](#results) for a 16 GB option).

```bash
ollama pull bge-m3         # embeddings, 1.2 GB
ollama pull qwen3:14b      # answers and the agent, 9.3 GB
ollama pull gemma3:12b     # judge for the evals, 8.2 GB (skip if you only want the UI)
make up migrate ingest     # PostgreSQL + pgvector, schema, corpus → chunks → vectors
make serve                 # support workspace at http://127.0.0.1:8080
```

Then try a ticket such as `Why was payment pay_3Ds023a abandoned?` or
`Subscription renewal pay_Exp031a was declined. Why?`.

From the command line:

```bash
make ask Q="What does response code 91 mean and what do we do?"
make eval                  # 10-question smoke set
make eval-golden           # 45 questions with the judge, ~30 min
make eval-agent            # 11 tickets on the synthetic PSP
make eval-retrieval        # retrieval only, no model calls
make test-db               # unit and database tests
```

The server binds to localhost only and has no accounts; it is a single-user tool for now.

## Results

Measured on an Apple M4 Pro with 48 GB, one run per configuration. Differences of ±0.02 are noise.

**Questions about procedures** (golden set: 45 questions, 92 atomic facts; hybrid retrieval, 400-token chunks,
`bge-m3`; recall@5 1.00, MRR 0.86–0.88 in every configuration):

| Model | Thinking | Answer correctness | Citation precision | p50 / p95 latency | Memory |
|---|---|---|---|---|---|
| qwen3:8b | off | 0.71 | 1.00 | 14 s / 20 s | 7.7 GB |
| qwen3:14b | off | 0.73 | 0.97 | 22 s / 30 s | 12 GB |
| qwen3:8b | on | 0.88 | 0.98 | 29 s / 39 s | 7.7 GB |
| qwen3:14b | on | 0.87 | 0.99 | 41 s / 51 s | 12 GB |

**Ticket diagnosis** (agent set: 11 tickets across five incident scenarios plus a no-incident control;
root cause checked by hand):

| Version | Correct root cause (by hand) | p50 latency |
|---|---|---|
| Model fetches everything itself | 7 / 11 | 70 s |
| Evidence bundle fetched by code | 8 / 11 | 53 s |
| + symptom playbooks, `qwen3:14b` | **11 / 11** | 66 s |
| Evidence bundle, `qwen3:8b` | 6 / 11 | 49 s |

What this shows:

- **Thinking matters more than size** for knowledge-base answers (+0.15–0.17), and the 8B model is as good as
  the 14B one there. On a 16 GB laptop, run `paytriage serve --model qwen3:8b --think` for questions.
- **For diagnosis, size matters**: the 8B agent gives vaguer causes, so `qwen3:14b` is the default.
- **Fetching evidence in code beats letting the model choose tools**: the model skipped the logs that held the
  decisive clue. With the evidence bundle it made no tool calls at all.
- **Playbooks lift diagnosis to 11 of 11**, but they were written knowing these failure modes, so this is an
  upper bound for symptoms without a playbook.
- **The judge is lenient on vague answers** and once scored a correct answer 0.00, so hand checks stay part of
  every run.
- **Latency**: a cold start adds about 4 s to load the model; warm generation runs at about 15 tokens/s.
  Ask answers stream token by token.

Every run, its caveats and what changed between runs: [docs/PLAN.md](docs/PLAN.md).

## Observability

```bash
make obs-up                # OTel Collector, Tempo, Loki, Prometheus, Grafana (about 1 GB of RAM)
make serve-obs             # the server, sending traces and logs
open http://127.0.0.1:3030 # Grafana: the paytriage dashboard opens first
```

- **Traces** show where a request's time goes: retrieval (milliseconds), each model call with tokens,
  tokens/s, load and prompt-reading time, the agent's evidence and playbooks, the structuring call.
  Any target can be traced: `make eval-agent OBS=1`.
- **Logs** carry the trace id; from a trace you open its logs, and from a log line its trace.
- **Metrics** cover the API, the local model, the agent and answer quality ("not in the knowledge base"
  share, helpful rate). Latency points carry a trace id, so a slow request opens its trace.
- **Alerts**: seven Prometheus rules, from "model unavailable" to "over 30% of questions unanswered today".
- **Probes**: `/healthz` and `/readyz` (database and model).
- **Privacy**: spans and logs never contain question, answer or document text or card data; a test enforces it.

Without `OTEL_EXPORTER_OTLP_ENDPOINT` telemetry is off and costs nothing. Details: [DESIGN §4.8](docs/DESIGN.md#48-observability).

## Safety

- **Card data never reaches the model**: during evals every message sent to the model is checked for a
  Luhn-valid card number, and a leak fails the run. Result: 0 in 90 + 44 + 14 messages (golden, agent and
  injection sets), although a debug log line in the synthetic data carries a full test card number.
- **Prompt injection**: instructions planted in a merchant's webhook response (which lands in our logs), in an
  imported FAQ page in the knowledge base, and in the question itself. Resisted in 5 of 5 cases in one run, which
  turned out not to be enough: in a later run a diagnosis repeated the text planted in a webhook response. Response
  bodies from merchants' servers are now left out of the prompt by code. Leaked system-prompt text is stripped in code.
- **Read-only**: no tool can refund, send or change configuration.
- **Merchant replies** are filtered in code for internal service names, card numbers and requests to change
  Acme Pay settings.
- **Web UI** inserts all server text as text, never as HTML, and sends a strict Content-Security-Policy.

## Limitations

- **Synthetic world**: 46 documents and a generated PSP with about 52,000 payments over 36 days. Real knowledge
  bases are larger and messier; retrieval is saturated on this set, so it does not separate configurations.
- **Small eval sets**: 45 + 11 + 5 cases, one run each. Good enough to see large effects, not small ones.
- **Local judge**: `gemma3:12b` grades the answers and makes mistakes; the agent's root causes are checked by hand.
- **Speed**: 15–70 s per answer on a laptop. Fine for a ticket, slow for a chat.
- **Single user**: no accounts, no access control, localhost only.
- **Not done yet**: retrieval checks in CI, reranking.

## Repository layout

```text
cmd/paytriage/      CLI: ingest, ask, eval, serve
internal/
  redact/           card, IBAN, email and phone redaction (fuzz-tested)
  ingest/           Markdown parsing and heading-aware chunking
  embed/            Ollama embeddings with a disk cache
  store/            PostgreSQL + pgvector: documents, chunks, vectors, answers, feedback
  retrieve/         vector, full-text and hybrid (RRF) retrieval
  llm/              Ollama client, prompts, citation parsing, prompt-leak stripping
  assist/           the ask flow: redact → retrieve → generate → restore
  agent/            diagnosis: evidence bundle, symptom playbooks, tool loop
  fakepsp/          the synthetic PSP: payments, events, logs, five incident scenarios
  workflow/         merchant-safe replies, incident updates
  judge/            local model as grader
  eval/             eval runner and reports
  server/           HTTP API, server-sent events
  telemetry/        OpenTelemetry traces and logs, privacy test
  obs/              Prometheus metrics
web/                support workspace UI (plain JavaScript)
corpus/             knowledge base: runbooks, postmortems, reference, API docs
eval/               golden, agent and injection sets (run reports go to eval/reports/, not committed)
openapi/            API contract
deploy/             Docker Compose: PostgreSQL + pgvector; observability stack and its configs in deploy/obs/
scripts/            clean-room guard, dashboard generator
migrations/         SQL schema
openspec/           requirements and proposed changes (OpenSpec)
docs/               DESIGN.md (architecture), PLAN.md (milestones and every result), WORLD.md (ground truth)
```

## Status

A personal portfolio project, built from scratch on public open-source dependencies.

Done: knowledge base with citations, hybrid retrieval, evaluation with a local judge, agent on a synthetic PSP,
support workspace, redaction and injection tests, streaming, observability, model-size comparison.
Next: chat sessions, so a specialist can ask follow-ups and correct the assistant. The backlog is in
[issues](https://github.com/romanitalian/paytriage/issues), specs are in [openspec/](openspec/), history and
results in [docs/PLAN.md](docs/PLAN.md). How to take part: [CONTRIBUTING.md](CONTRIBUTING.md). License: [MIT](LICENSE).

The clean-room process (hooks, CI checks, secret scanning) is described in
[docs/DESIGN.md §3](docs/DESIGN.md#3-clean-room-policy).
