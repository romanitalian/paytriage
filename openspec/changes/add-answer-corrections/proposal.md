# Proposal

Issue: https://github.com/romanitalian/paytriage/issues/6 (epic https://github.com/romanitalian/paytriage/issues/1).

## Why

A specialist often knows better than the assistant. Today that knowledge is lost: an answer can be rated, not fixed.

## What Changes

- A specialist corrects an answer; the rest of that session follows the correction.
- A correction can be changed and removed; a session holds at most five, each kept whole in the prompt.
- A correction exports as an eval case or a knowledge-base draft that a person reviews.

Out of scope: fine-tuning model weights, changing the knowledge base without review. Corrections shared between sessions.

## Capabilities

### New Capabilities
- `answer-corrections`: a specialist's corrections and how they improve later answers.

### Modified Capabilities

## Impact

- New migration: `corrections`. `internal/chat`, `internal/store`, `internal/server`, OpenAPI contract, chat view, multi-turn eval.
- Prompts of conversations without corrections do not change.
