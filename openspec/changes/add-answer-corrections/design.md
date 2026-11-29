# Design

## Context

Builds on chat sessions: messages are stored redacted and reference `answers`.

## Goals / Non-Goals

**Goals:**
- The correction is used at once in its session and becomes a checked improvement later.

**Non-Goals:**
- Training weights.

## Decisions

1. A correction is kept whole in the prompt and outranks assistant messages, so a wrong first diagnosis does not
   anchor the conversation.
2. Export goes through a person: an eval case, or a Markdown draft for `corpus/`.

## Risks / Trade-offs

- A wrong correction misleads its session only → nothing is shared before review.
