# Proposal

## Why

Every answer today is one-shot: the specialist asks, gets an answer, and the next question starts from zero.
Real support work is a conversation: "why was it declined?", "was the customer charged?", "what about the other
payment?", "write it shorter for the merchant". The specialist has to repeat the context each time and cannot
dig deeper or correct the assistant.

## What Changes

- A chat session: the specialist opens a session from a ticket or a question and keeps asking follow-ups; the
  model sees the conversation so far, the evidence and the sources.
- Session history is stored redacted, can be listed, reopened after a restart, renamed and deleted.
- A follow-up such as "and the second payment?" is resolved against the conversation before retrieval.
- The specialist can correct an answer; a correction stays in the session's context and can be exported as an
  eval case or a knowledge-base draft that a person reviews.
- Chat endpoints are added next to the existing ones; `/v1/ask` and `/v1/diagnose` keep working.

Out of scope: fine-tuning model weights, accounts and shared sessions, sending messages to merchants.

## Capabilities

### New Capabilities
- `chat-sessions`: multi-turn conversations with stored history, bounded context and grounded follow-ups.
- `answer-corrections`: a specialist's corrections and how they improve later answers.

### Modified Capabilities

## Impact

- New migration: `sessions` and `messages` tables.
- `internal/assist`, `internal/agent`, `internal/llm`: accept earlier turns; new context builder.
- `internal/server`, `openapi/paytriage.yaml`: session endpoints, streaming replies.
- `web/`: chat view with a list of sessions.
- `eval/`: a multi-turn set; the PAN guard and injection tests cover history.
- Latency: longer prompts. Reading the prompt already takes about 30 of 40 seconds of a diagnosis call, so the
  context budget is part of the change.
