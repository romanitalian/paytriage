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
- **Agent with read-only tools**: payment lookup, event history, provider status, logs.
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

_Filled in after milestone M2 (retrieval and answer quality) and M5 (latency, model sizes)._
