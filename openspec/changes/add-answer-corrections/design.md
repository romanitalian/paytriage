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
2. It is placed right after the answer it corrects, so the prompt before it stays the same and is not read again. When
   that turn is shortened, the correction moves to the front.
3. The instruction how to treat corrections travels with them. The system message stays as measured.
4. A correction that contradicts a fact is followed, and the answer names the fact: the specialist may know more than
   the data, or be wrong, and should see the disagreement.
5. Export goes through a person: an eval case, or a Markdown draft for `corpus/`.

## Risks / Trade-offs

- A wrong correction misleads its session only → nothing is shared before review.
