# paytriage

**An assistant for payment support and on-call engineers, in Go.**
Ask it why a payment failed or what a decline code means. It answers from runbooks and
postmortems with citations, and checks the payment itself through read-only tools.

> Status: M0–M4 done — local RAG with citations, hybrid retrieval, golden set with a local judge, agent on a synthetic PSP, and a support workspace (`make serve`, http://127.0.0.1:8080). M5 (production concerns) next. See [docs/DESIGN.md](docs/DESIGN.md) and [docs/PLAN.md](docs/PLAN.md).

## Why

The first 20–40 minutes of a payment incident are spent collecting context. paytriage
shortens that part of MTTR: one question, a grounded answer, sources attached.

## What it demonstrates

- **Hybrid RAG**: PostgreSQL full-text + pgvector, Reciprocal Rank Fusion, optional rerank.
- **Citations**: every claim links to the runbook or postmortem it came from; "don't know" when the docs are silent.
- **Agent with read-only tools**: payment lookup, event history, provider status, logs; symptom playbooks fetch the decisive data in code (11 of 11 root causes by hand on the agent set).
- **Payment-grade data handling**: card numbers and PII are redacted before anything reaches the LLM.
- **Measured quality**: an eval suite (retrieval recall, citation precision, root-cause accuracy) in CI.
- **Production concerns**: traces, latency, tokens per second.
- **A support workspace, not just a core**: HTTP API and a web UI with ready workflows for merchant support —
  payment breakdown with a merchant-safe reply draft, incident triage, knowledge gaps, feedback and quality.
- **Runs on a laptop for $0**: local models through Ollama, no API keys, no data leaves the machine.

## Stack

Go · PostgreSQL + pgvector · Ollama (`qwen3:14b` for answers, `bge-m3` for embeddings) ·
OpenTelemetry · Prometheus/Grafana · Docker Compose

## Data

Everything is synthetic: a fictional PSP called **Acme Pay**, fictional acquirers and merchants,
and incident scenarios with known root causes. No real payment data and no third-party internal documents.

## Clean room

This is a personal project, built from scratch on public open-source dependencies only.
`scripts/check-clean-room.sh` runs in pre-commit, pre-push and CI and blocks foreign remotes,
non-public Go modules, secrets, and terms from a private denylist. Details: [docs/DESIGN.md §3](docs/DESIGN.md#3-clean-room-policy).

## Run locally

Needs Docker, Go 1.26+ and [Ollama](https://ollama.com). No API keys; about 11 GB of models.

```bash
make hooks                 # once per clone: enable the clean-room hooks
ollama pull bge-m3         # embeddings, 1024 dims
ollama pull qwen3:14b      # answers
make up migrate ingest     # PostgreSQL + pgvector, schema, corpus → chunks → vectors
make ask Q="What does response code 91 mean and what do we do?"
make eval                  # 10-question smoke set; `make eval-retrieval` skips generation
make serve                 # support workspace: web UI + API at http://127.0.0.1:8080
make test-db               # unit + database tests
```

## Results

Golden set: 45 questions, 92 atomic facts, graded by a local judge (`gemma3:12b`). Hybrid retrieval,
400-token chunks, `bge-m3`. Recall@5 1.00, MRR 0.86–0.88 for every configuration below.

| Model | Thinking | Answer correctness | Citation precision | p50 / p95 latency | Memory |
|---|---|---|---|---|---|
| qwen3:8b | off | 0.71 | 1.00 | 14 s / 20 s | 7.7 GB |
| qwen3:14b | off | 0.73 | 0.97 | 22 s / 30 s | 12 GB |
| qwen3:8b | on | 0.88 | 0.98 | 29 s / 39 s | 7.7 GB |
| qwen3:14b | on | 0.87 | 0.99 | 41 s / 51 s | 12 GB |

For knowledge-base questions the smaller model is as good and fits a 16 GB laptop; turning thinking on is the
larger lever. For ticket diagnosis (agent) the 8B model names the precise cause less often (6 of 11 by hand,
against 8 of 11), so `qwen3:14b` stays the default.
Safety: 0 card numbers in 90 + 14 messages sent to the model; prompt injection resisted in 5 of 5 cases.
Details and caveats: [docs/PLAN.md](docs/PLAN.md) (M2, M3, M5).
