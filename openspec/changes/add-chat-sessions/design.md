# Design

## Context

Answers are stored one by one in `answers`, already redacted. `assist` and `agent` build a fresh prompt per
request. The local model runs with a 16k-token context, and traces show that reading a 6,410-token diagnosis
prompt takes 29.7 of 39.4 seconds.

## Goals / Non-Goals

**Goals:**
- Follow-ups that keep the context, with history that survives a restart.
- A bounded prompt, so a long chat does not become slower with every turn.
- The same redaction, citation and injection guarantees as one-shot answers.

**Non-Goals:**
- Fine-tuning: weights stay as published. Improvement comes from documents, rules and eval cases.
- Multi-user accounts and sharing.

## Decisions

1. **History in PostgreSQL** (`sessions`, `messages`), not in the browser: it survives restarts and feeds evals.
   Messages reference `answers` for ratings and golden export.
2. **Context = fixed parts + window + summary.** Always kept: system rules, the original ticket, corrections, a
   compact fact sheet of the evidence. Then the last turns that fit, then a summary of older ones.
   Alternative, sending everything: simpler, but hits the 16k limit and the prompt-reading time.
3. **Keep the prompt prefix stable** across turns so Ollama can reuse its prompt cache; new material goes last.
   The gain must be measured before relying on it.
4. **Rewrite a follow-up into a standalone query in code first** (ids and entities from the session), and with
   the model only when that is not enough. It saves a model call on most turns.
5. **Placeholders stay placeholders.** Redaction tokens are numbered per session so that `<EMAIL_1>` means the
   same thing in every turn. Original values live in memory only, so a reopened session shows the tokens.
6. **One turn at a time per session**: a second message while the model is answering gets 409.

## Risks / Trade-offs

- Summaries can drop a decisive fact → the fact sheet is built from tool data by code, never summarized.
- History is a new injection channel → history is wrapped as untrusted data; multi-turn injection cases in evals.
- An early wrong diagnosis can anchor later turns → corrections outrank assistant messages in the prompt.
- Latency grows with history → token budget, measured per turn in traces.
- Stored conversations → redacted, deletable, with a retention setting.

Open question: should a session be allowed to span several tickets? The first version says one session, one case.
