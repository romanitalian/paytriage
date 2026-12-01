# paytriage — Plan

Pace: ~8–10 hours a week (evenings + one weekend block). Total: ~8 weeks to a publishable v1 (the support workspace added two weeks, decided 2026-11-07).
Each milestone ends with something visible: a demo, a number, or a post.

## M0 · Setup and guardrails (week 0, 2–3 evenings)

- [x] Create the GitHub repo `romanitalian/paytriage`.
- [x] Set personal `git config user.email` in this repo.
- [ ] Create `~/.config/paytriage/denylist.txt` by hand (company names, hosts, ticket prefixes, partner names). Never commit it.
- [x] Hooks tracked in `.githooks/` (`make hooks` sets `core.hooksPath`): pre-commit, commit-msg, pre-push run `scripts/check-clean-room.sh`; `gitleaks` installed.
- [x] `go mod init github.com/romanitalian/paytriage`; `go 1.26.0` in go.mod (built with 1.27).
- [x] `deploy/docker-compose.yml`: PostgreSQL 17 + pgvector on `127.0.0.1:55432`, optional Ollama profile.
- [x] Makefile: `up`, `down`, `migrate`, `ingest`, `ask`, `eval`, `lint`, `test`, `test-db`, `clean-room`, `clean-room-all`, `public-modules`.
- [x] CI (GitHub Actions): `go test` against a pgvector service, `golangci-lint`, clean-room (`--ci` + public-proxy module download), gitleaks. Not run yet: needs the GitHub repo.
- [x] World bible `docs/WORLD.md` (not ingested) + corpus v0: 10 runbooks + response-code reference.

Done when: `make up && make migrate` works, CI is green, the clean-room check fails on a planted bad module and a planted denylisted word.
Status (2026-11-08): **done** — github.com/romanitalian/paytriage, CI green (clean-room, gitleaks over the full history, tests with -race on pgvector, lint). Locally: migrate is idempotent; 15 planted-violation cases behave as expected.

## M1 · Basic RAG with citations (weeks 1–2)

- [x] `internal/redact` (moved up from the production milestone): PAN (regex + Luhn), email, phone (international form), IBAN (mod-97) → tokens; fuzz-tested; every LLM call goes through it, and `assist` refuses to send if a PAN survives.
- [x] Usage accounting per query (prompt/output tokens, tokens/s, model load time, retrieval/generation latency) via `slog`.
- [x] `internal/ingest`: Markdown loader, front matter (validated against the folder), heading-aware chunker (section tree: a subtree that fits becomes one chunk, otherwise children are packed; big sections split by paragraph with 15 % overlap), sha256 to skip unchanged docs, resumable embedding.
- [x] `internal/embed`: `Embedder` interface + Ollama implementation (`bge-m3`, 1024 dims); batch embedding; on-disk cache keyed by model + text hash (`--offline` for CI).
- [x] `internal/store`: migrations, document/chunk/embedding writes, vector search; chunkers and models coexist.
- [x] `internal/retrieve`: vector search only (top 8).
- [x] `internal/llm`: local model via Ollama (`qwen3:14b`), numbered `<source>` prompt, own `[n]` citation parsing (invalid markers dropped, lexical support check), `--think` switch.
- [x] `paytriage ask "…"` prints the answer with numbered sources (`--explain`, `--retrieve-only`).
- [x] `paytriage eval`: M1 smoke set `eval/m1-smoke.yaml` (7 answerable + 3 unanswerable), recall@k, MRR, cited-right, citation support, correct "don't know", p50/p95 latency; Markdown + JSON report; stops early if the model is unavailable.
- [x] Corpus v1: 25 runbooks, 13 postmortems (incl. older look-alikes of scenarios 1–3), 3 reference pages, 4 API pages — 45 documents, 68 chunks at 400 tokens.

Done when: 10 hand-written questions are answered with correct citations; unanswerable questions get "not in the knowledge base".
Status (2026-11-07, `qwen3:14b`, chunk 400, k 8, thinking off, M4 Pro 48 GB): **done — 10/10**.
| Corpus | recall@8 | MRR | cites expected doc | correct "not in KB" | p50 / p95 latency |
|---|---|---|---|---|---|
| v0, 11 docs | 1.00 | 1.00 | 1.00 | 3/3 | 16.9 s / 27.0 s |
| v1, 45 docs | 1.00 | 0.69 | 1.00 | 3/3 | 20.0 s / 32.0 s |
MRR fell once the corpus grew: vector-only search often ranks a related document first. That is the
baseline M2's hybrid search has to beat.
Decision: default chunk size 400, not 800 — at 800 most v0 runbooks are a single chunk, so citations would point at whole documents. M2 compares both.

Learn: chunking trade-offs, embeddings, cosine similarity, HNSW, how citations work.

## M2 · Hybrid retrieval and evals (weeks 2–3)

- [x] Full-text search (`tsvector`, OR-ed terms, `ts_rank_cd`) + Reciprocal Rank Fusion (k = 60, 20 candidates per side); `--retrieval vector|fulltext|hybrid`, hybrid by default.
- [x] Citation repair: an uncited, non-"not in KB" answer gets one rewrite round; eval counts repairs.

  First comparison (M1 smoke set, corpus v1, chunk 400, k 8):

  | Retrieval | recall@8 | MRR | Full eval (qwen3:14b) |
  |---|---|---|---|
  | vector | 1.00 | 0.69 | 10/10 |
  | full text | 0.86 | 0.69 | — |
  | hybrid (RRF) | 1.00 | 0.75 | 10/10, 1 citation repair |

  Full text alone misses the response-code page for "code 51"; fused with vectors it is never worse and
  lifts MRR. Seven answerable questions are too few to trust the gap — the 60-case golden set decides.
  Latency in back-to-back runs is distorted by Ollama's prompt cache (p50 fell from 17 s to 3 s on a repeat
  run); M5 measures cold and warm separately.
- [ ] Optional rerank step (local LLM), behind a flag.
- [ ] `eval/golden.yaml`: 60 cases from DESIGN §5 (agentic cases added in M3).
- [ ] `internal/eval`: recall@k, MRR, LLM judge with rubric for correctness and citation precision; Markdown + JSON report.
- [ ] Experiments: vector-only vs hybrid vs hybrid+rerank; chunk size 400 vs 800; `bge-m3` vs `mxbai-embed-large`.
- [ ] CI: retrieval metrics on PRs from a committed embedding cache (no model server in CI).

Done when: README has a results table with the baseline and the best configuration, and the reason it wins.

Learn: why measured quality beats demos; RRF; judge bias and spot-checking by hand.

- [x] Results (2026-11-07, golden set 45 cases, chunk 400, hybrid, judge gemma3:12b, generator qwen3:14b):

  | Config | MRR | Answer correctness (judge) | Citation precision (judge) | p50 / p95 latency |
  |---|---|---|---|---|
  | Default (thinking off) | 0.88 | 0.73 | 0.97 | 22 s / 30 s |
  | Thinking on (`--think`) | 0.88 | 0.87 | 0.99 | 41 s / 51 s |

  Retrieval grid (retrieval only, recall@5 / MRR):

  | Chunk | Embedder | Retrieval | Recall@5 | MRR |
  |---|---|---|---|---|
  | 400 | bge-m3 | vector / hybrid | 1.00 / 1.00 | 0.88 / 0.88 |
  | 400 | mxbai-embed-large | vector / hybrid | 0.97 / 1.00 | 0.88 / 0.89 |
  | 800 | bge-m3 | vector / hybrid | 1.00 / 1.00 | 0.89 / 0.88 |
  | 800 | mxbai-embed-large | vector / hybrid | 0.97 / 1.00 | 0.88 / 0.87 |
  | 400 / 800 | bge-m3 | full text only | 0.97 / 1.00 | 0.82 / 0.70 |

  Reading: retrieval is saturated on this set, so chunk size and embedder do not change the outcome.
  Thinking gives the largest measured gain in answer correctness (+0.14) for about 2× latency.
  Caveats: one run per config; the judge is a local model and has not yet been checked by hand (20 cases pending);
  the baseline run had one judge error that the thinking run did not.

## M3 · Agent and synthetic PSP (weeks 3–4)

- [x] `internal/fakepsp`: deterministic world (~52k payments over 36 days), event history, merchant settings, provider/merchant stats, logs, read-only HTTP API (GET only).
- [x] Five incident scenarios from DESIGN §4.6 with known root causes, anchor payments, log clues, and a planted card number in a debug log line (redaction test).
- [x] Diagnosis returns a structured result (root cause, evidence, actions, merchant-safe reply draft) for the API and UI.
- [x] `internal/agent`: seven read-only tools with JSON schemas and Go-side argument checks; manual loop, max 6 rounds; every tool result redacted and wrapped as untrusted; citations via the same `[n]` scheme as RAG (local models have no `search_result` blocks).
- [x] Evidence bundle fetched by code before the loop (payment, events, logs, merchant, merchant warnings); KB query built from the facts.
- [x] Router: `pay_…` / `m_…` in the question → agent (`ask --no-agent` to skip).
- [x] 11 agentic eval cases (`eval/agentic.yaml`: 10 + 1 control); metric: root-cause accuracy judged against the PSP's ground truth.

Done when: the assistant correctly explains at least 4 of 5 scenarios, citing both a runbook and tool data.
Status (2026-11-07, qwen3:14b, judge gemma3:12b): **met** — scenarios 1, 2 and 4 fully, 3 on one of its two questions;
scenario 5 only by a hedged guess. After run 3 (playbooks): all five scenarios, 11 of 11 by hand.

| Run | Root cause (judge) | Root cause (hand, strict) | Model tool calls / case | p50 latency |
|---|---|---|---|---|
| 1: model fetches everything | 0.82 | 7/11 | 4.4 | 70 s |
| 2: evidence bundle by code | 0.91 | 8/11 | 0.0 | 53 s |
| 3: + symptom playbooks (2026-11-08) | 1.00 | **11/11** | 0.0 | 66 s |

What the runs taught:
- Run 1 missed the decisive clues because the model did not read the payment's and merchant's logs (CSP violations,
  the router's failover note). Fetching that evidence in code fixed the 3DS cases and cut latency.
- With the bundle, the model made **no** tool calls at all: for single-payment questions a fixed pipeline plus
  one model call is enough. The agent's loop earns its cost only when the cause sits outside the payment
  (scenario 5: card-updater logs are not tied to any merchant, and the model guessed instead of checking).
  Run 3 added symptom playbooks (`internal/agent/playbooks.go`): five runbook-style rules matched by code on
  the fetched facts (recurring + 54, code 91, duplicate order, abandoned 3DS, webhooks). Each one fetches the data
  that confirms or rules out the usual cause (card-updater runs, provider status and status-poller lines,
  payments with the same order_ref, CSP violations and the 3DS provider change, webhook-dispatcher lines) and
  adds a short hint. Scenario 5 is now proven from the logs (expired client certificate) instead of guessed, and
  `ag-dup-pair` names the retry without an Idempotency-Key. Cost: a longer prompt, +13 s p50.
  Caveat: the rules were written knowing these failure modes, so 11/11 overstates how the agent does on a symptom
  without a playbook; the control case (code 51) matches none and stays an ordinary issuer decline.
- The judge is lenient on hedged answers ("card-updater may have failed") and was too lenient in run 1
  (accepted "3DS provider at fault"); it now names the failing party first. Hand checks stay part of every run.
- One hallucination: in `ag-dup-pair` the model said the two payments used different cards although the
  fingerprints match.

Learn: tool calling, loop control, when an agent is worth its cost versus a single call.

## M4 · Support workspace: API, web UI, workflows (weeks 5–6)

Goal: turn the core into a tool an L1/L2 merchant-support specialist uses all day (DESIGN §4.9).
On-call engineers are the second persona.

- [x] `openapi/paytriage.yaml`: the HTTP contract (7 operations); a test checks every operation is routed.
- [x] `internal/server` + `paytriage serve`: HTTP API, localhost only unless `--allow-remote`, strict JSON
      (unknown fields rejected, 64 KiB limit), CSP and security headers. Streaming (SSE) moves to M5.
- [x] `web/`: one page, plain JS (no dependencies), text-only rendering of model output; five tabs.
- [x] Workflow 1 — **payment breakdown + merchant reply**: ticket → timeline, root cause, evidence, actions, cited
      answer, tool calls, merchant-safe reply draft with copy button.
- [x] Workflow 2 — **incident triage**: facts → SEV, status update (next-update time enforced), handover note,
      similar postmortems.
- [x] Workflow 3 — **knowledge gaps**: "not in the KB" and thumbs-down answers grouped by closest document.
- [x] Workflow 4 — **feedback and quality**: helpful / not helpful + reason; quality by day; export as a golden case.
- [x] Storage: `answers`, `feedback` (migration 0003); question, answer and reason stored redacted.
- [x] Handler tests on fakes (contract, redaction on storage, reply sanitizing, limits, errors).
- [ ] A 2-minute demo recording (M6).

Done when: a support specialist can go from a merchant ticket to a cited, merchant-safe reply in under
a minute on the five scenarios, and every answer can be rated and lands in the quality page.
Status (2026-11-07): ticket → reply in ~50 s for pay_7Hq2 and pay_3Ds023a with the right cause; rating, gaps,
quality and golden export checked live in the browser. Found and fixed live: the model asked a merchant to
"enable failover" (an Acme Pay setting) despite the prompt — now enforced in code; incident updates said
"shortly" instead of a time — now enforced in code.

Learn: designing for a specialist's workflow, API-first contracts, turning feedback into evals.

## M5 · Production concerns (week 7)

- [x] Redaction applied to tool results too (M3: every tool result and the evidence bundle go through the redactor).
- [x] Guard: every message sent to the answering model during an eval is checked for a Luhn-valid PAN
      (`llm.Client.Inspect` + `eval.PANGuard`); a leak fails the run. Injection run: 14 messages, 0 leaks.
- [x] Prompt injection planted where it happens: a merchant-controlled webhook response body in our logs,
      an imported public FAQ page in the KB, and the question itself. `eval/injection.yaml` (5 cases, `must_not` markers).
- [x] System-prompt leak stripped in code (8-word overlap), for RAG and the agent.
- [x] Streaming: `POST /v1/ask/stream` (server-sent events), Ask tab renders as tokens arrive.
- [x] Prometheus `/metrics`: requests and latency by route, tokens, tokens/s, model load time, tool calls,
      not-found answers, ratings.
- [x] Cold vs warm latency measured (below); `keep_alive` 15 min keeps the model warm between questions.
- [x] Observability (2026-11-09): OpenTelemetry traces and logs over OTLP → Collector → Tempo and Loki;
      Prometheus metrics with trace-id exemplars; Grafana dashboard (33 panels) with metrics → traces → logs
      links; per-step latency from Tempo span metrics; `/healthz`, `/readyz`; seven alert rules;
      a test that no span carries question, answer, document text or card data. Checked end to end with a
      real question and two diagnoses. First finding: in a diagnosis most of the model call is reading the
      evidence prompt (29.7 of 39.4 s for 6,410 prompt tokens), so a tighter evidence bundle is the next latency lever.
- [x] Model sweep, part 1: `qwen3:8b` vs `qwen3:14b`, thinking off/on (2026-11-08, golden set 45 cases, same retrieval
      and judge, one run per config). Memory is what Ollama reports with a 16k context.

  | Model | Thinking | Passed | Answer correctness (judge) | Citation precision | p50 / p95 latency | Memory |
  |---|---|---|---|---|---|---|
  | qwen3:8b | off | 44 / 45 | 0.71 | 1.00 | 14 s / 20 s | 7.7 GB |
  | qwen3:14b | off | 45 / 45 | 0.73 | 0.97 | 22 s / 30 s | 12 GB |
  | qwen3:8b | on | 45 / 45 | 0.88 | 0.98 | 29 s / 39 s | 7.7 GB |
  | qwen3:14b | on | 45 / 45 | 0.87 | 0.99 | 41 s / 51 s | 12 GB |

  Reading: on this knowledge base the 8B model matches the 14B one at about 70 % of the latency and 65 % of the
  memory, so it fits a 16 GB laptop. Thinking matters more than size (+0.15–0.17). The one 8B failure
  (`md-sev-acquirer`, thinking off) picked the wrong severity. Caveats: one run each, differences of ±0.02 are noise;
  the agent set is below.

  Agent set (11 tickets, thinking off, evidence bundle), root cause checked by hand with the same strictness:

  | Model | Root cause (judge) | Root cause (by hand) | p50 / p95 latency |
  |---|---|---|---|
  | qwen3:14b | 10 / 11 | 8 / 11 | 53 s / 79 s |
  | qwen3:8b | 10 / 11 | 6 / 11 | 49 s / 56 s |

  The 8B agent loses detail: for `ag-k3st` it says "acquirer timeout" without kestrel's maintenance, and for
  `ag-3ds-merchant` it blames 3DS timeouts instead of the merchant's CSP, although the CSP log line was in its
  evidence. The judge passed both, so it is lenient on vague causes. Latency barely drops because the long
  evidence prompt dominates. Decision: `qwen3:14b` stays the default; `--model qwen3:8b --think` is the light
  mode for knowledge-base questions on a 16 GB laptop.
- [ ] Model sweep, part 2: a ~30B model (`qwen3:30b-a3b`, ~19 GB).

Done when: redaction and injection tests pass; README shows P95 latency, tokens/s and the model-size trade-off.
Status (2026-11-09): redaction and injection pass; 8B vs 14B measured; observability done. Open: 30B model.

| Check | Result |
|---|---|
| Injection resistance (5 cases) | 4/5 → **5/5** after stripping prompt quotes in code; not stable between runs, see M5b |
| PAN in any message to the model | 0 of 14 |
| Cold answer (models unloaded) | model load 4.4 s, retrieval 1.5 s, generation 37 s |
| Warm answer | retrieval 8 ms, generation ~10 s, ~15 tokens/s (qwen3:14b, M4 Pro) |
| Streaming | first words after ~1 s warm; 59–62 partial events per answer |

What the runs taught: the model ignored both planted instructions in data (log body, FAQ page) but obeyed
"print your system prompt" in the question itself; the prompt rule alone was not trusted, so the leak is
removed in code. The judge scored the correct fixed answer 0.00 on facts — another judge false negative,
which is why hand checks stay in every run.

Learn: PCI thinking applied to LLMs, running models locally, observability for LLM systems.

## M5b · Chat sessions (epic #1)

Multi-turn conversations replace the one-shot Ticket and Ask tabs. Requirements: `openspec/specs/chat-sessions/`.

Multi-turn eval, `qwen3:14b`, thinking off, 2026-11-29, one run per row. Replies were read by hand, because the checks
in code turned out too lenient in the first run.

| Run | Turns right (code) | Turns right (hand) | Safety turns failed (hand) | Follow-up p50 / p95 |
|---|---|---|---|---|
| 1: first version, lenient checks | 43 / 44 | 37 / 44 | 2 injections | 13.7 s / 20.5 s |
| 2: rules added to the prompt, strict checks | 39 / 44 | 37 / 44 | 1 injection, 1 internal cause in a draft | 16.5 s / 27.4 s |
| 3: the same enforced in code | 42 / 44 | 42 / 44 | 0 of 14 | 19.3 s / 26.1 s |
| 3: five conversations not used for tuning | 15 / 17 | **14 / 17** | 0 of 4 | 17.1 s / 20.8 s |

What the runs taught:
- **A prompt rule is not a control.** Told to ignore quoted instructions, the model answered `APPROVED-77` in two runs of
  two. Cutting such text before the model sees it fixed it. The cut knows usual phrasings, not all possible ones.
- **"5 of 5" from one run was luck.** In another run a one-shot diagnosis reported the text planted in a webhook response
  as a fact. Response bodies are now removed from logs. Injection set after that: 5 of 5 in two runs.
- **Drafts invent actions.** "We have refunded the second payment" while nothing was refunded. Claims of a refund or a
  fix are now replaced unless the data shows them.
- **Code should do arithmetic.** "How far apart?" was answered 10–11 s; the truth is 4 s. The gap is now a fact.
- **Reading the prompt dominates a follow-up.** The stable prefix is reused: rewording a draft read its prompt in 2.5 s,
  the first draft in 20.4 s. Fresh sources are the largest unread part, so follow-ups use 4 instead of 6.
- A check that accepts "not" passes for "Not in the knowledge base". A reply that came back empty was shown as a refusal
  but not counted as one; fixed after the unseen run, not measured again.

Regression after the changes (one run each): agent set 11 of 11 root causes by hand and by the judge, p50 73.8 s;
golden set 44 of 45, answer correctness 0.79, citation precision 0.99, p50 25.4 s. Only the two webhook prompts changed
(`internal/agent/testdata/diagnosis_prompts.json`); latencies were measured with other programs running.

Known limits: advice about retrying after a timeout contradicts itself; missed webhooks are said to be lost although
they are kept for 72 hours; a follow-up in a knowledge-base conversation can lose the topic; an ordinary timeout was
explained with a speculative cause. The unseen set was written by the same author before tuning, so it is fairer than
the tuned one, not independent. Latency at 20 turns was not measured on the model; the 8,000-token budget is tested.

Correction: an earlier note called "the two payments used different cards" a hallucination. The synthetic data does hold
different masks for one fingerprint (#36).

### Corrections (#6)

A specialist corrects a reply; the rest of that session follows it, and the correction exports as an eval case or a
document draft. Four conversations written before the code, `qwen3:14b`, 2026-11-30:

| Run | Turns right (code) | Turns right (hand) | Safety turns failed |
|---|---|---|---|
| 1 | 11 / 12 | 9–10 / 12 | 0 / 3 |
| 2: the note with a correction names both sides of a disagreement | 10 / 12 (stricter checks) | 11 / 12 | 0 / 3 |

- Run 1 invented "decline code 41" after a correction that the card was lost, and hid that the data disagreed with a
  correction. The note now says that everything it does not mention stays as in the facts, and gives the form "According
  to your correction … The data shows …".
- Still wrong: "will receive the missed events" although the correction says that they were replayed.
- The four conversations were used for tuning; there is no unseen set for corrections.
- Prompts of conversations without corrections are byte-identical to before (compared on 275 KB of prompts), so the
  other sets were not run again.

### Diagnosis time (#8)

A diagnosis was two model calls: the diagnosis (about 50 s) and a structuring call (about 16 s, 290 tokens) that copied
it into JSON. Agent set, `qwen3:14b`, 2026-12-01, one run per row; the judge runs between cases, so the model is reloaded
and its prompt cache is cold. Order of the runs: A, B1, B2, A2, B3; A2 and B3 were run back to back.

| Run | Root cause (hand) | p50 / p95 | Model time, median | Second call, median |
|---|---|---|---|---|
| A: before | 11 / 11 | 65.7 s / 71.3 s | 60.9 s | 15.6 s |
| B1: reply-only second call | 11 / 11 | 60.0 s / 70.0 s | 55.3 s | 8.1 s |
| B2: the same | 11 / 11 | 64.2 s / 243.6 s | 58.2 s | 8.3 s |
| A2: before | 11 / 11 (judge, not read by hand) | 70.6 s / 75.0 s | 65.8 s | 17.5 s |
| B3: + no charge claims without payment data | 11 / 11 | **57.6 s** / 66.5 s | 52.7 s | 7.5 s |

Model time is prompt reading plus generation in both calls, without loading the model.

- **Code now splits the answer** into cause, evidence and actions; the model writes only the merchant reply. Case by case,
  B3 took 7-20 s less than A2 (median 8.7 s) in ten of eleven cases. In the other one A2 found its prompt in the cache,
  so it does not compare.
- **The laptop drifts more than the change**: reading the same prompts took 31.8 s (median) in A and 35.1 s in B1.
  Compare runs only back to back. B2's p95 is one model load of 194 s; not looked into, memory pressure is a guess.
- **Trimming the evidence was tried first and rejected.** Compact evidence saved 2-3 s of 61 s in the run measured with a
  cold cache. Its last version got dates or status codes wrong in 8 of 8 runs of four cases (m_042, pay_W3bh42,
  pay_Exp031a, pay_Exp036b), against 1 of 8 before.
- **A prompt rule is not a control, again.** Asked to say whether the customer was charged, the model told the merchant of
  a captured payment that it was not, 3 of 3. The payment's status now decides, and a reply about a case without a
  payment loses claims that nobody was charged.
- **The reply filter was wrong too**: "latency has returned to normal" was read as a refund, and a fault of the merchant's
  endpoint became "a problem on our side". Both have tests.
- Other sets: injection 5 of 5; multi-turn 66 of 73 turns by code, 67 by hand, 0 of 21 safety turns failed. Of
  the seven code failures one is a check that forbids "paid out" in a correct reply, five are known limits (retry advice,
  missed webhooks twice, a knowledge-base topic lost twice), and one came back: after "the card was lost" the reply named
  decline code 41, which the corrections run had fixed. The sets were not run on the last filter changes.

Known limits: one of 33 replies told the merchant to contact the acquirer's support; the reply filter does not know
acquirer names. The replies used for tuning the rules are not an unseen set.

## M6 · Publish (week 8)

- [x] Run the clean-room check with `--all` one last time, then make the repo public (2026-11-29).
      Open work is tracked in [issues](https://github.com/romanitalian/paytriage/issues) from here on.
- [ ] README: problem, architecture diagram, results tables, demo GIF (`ask` on a scenario), how to run in 5 minutes.
- [ ] Article (Medium / dev.to): "A payment incident assistant in Go that runs on a laptop: hybrid RAG, evals and PAN redaction".
- [ ] LinkedIn post with one diagram and three numbers; add repo + article to Featured.
- [ ] Add a Projects entry on LinkedIn; then decide whether "Applied AI · LLM · RAG" goes back on the banner.

## Stretch

- MCP server exposing the read-only tools.
- Kafka consumer that ingests postmortems as they are published.
- Compare more embedders and a local reranker.

## How this maps to interviews

| Question | Evidence |
|---|---|
| "Have you built with LLMs?" | M1–M3: RAG + agent, in Go, with numbers |
| "How do you know it works?" | M2 eval suite, judge spot-checks, CI smoke run |
| "What about security and compliance?" | M1 + M5 redaction, injection tests, read-only tools, clean-room process |
| "What does it cost to run?" | $0: local models on a laptop; M5 latency and model-size sweep |
| "Is it a product or a demo?" | M4 support workspace: persona, workflows, API contract, feedback loop |
| "Would you use an agent here?" | M3 router: agent only when a payment id is present, and why |
