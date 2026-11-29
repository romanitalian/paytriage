# Proposal

Issue: https://github.com/romanitalian/paytriage/issues/6 (epic https://github.com/romanitalian/paytriage/issues/1).

## Why

A specialist often knows better than the assistant. Today that knowledge is lost: an answer can be rated, not fixed.

## What Changes

- A specialist corrects an answer; the rest of that session follows the correction.
- A correction exports as an eval case or a knowledge-base draft that a person reviews.

Out of scope: fine-tuning model weights, changing the knowledge base without review. Starts after `add-chat-sessions`.

## Capabilities

### New Capabilities
- `answer-corrections`: a specialist's corrections and how they improve later answers.

### Modified Capabilities

## Impact

- `internal/chat`, `internal/store`, session endpoints, chat view, eval export.
