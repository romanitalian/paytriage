# Design

## Context
The prompt asks for `Cause:`, `Evidence:` and `What to do:`. All 33 recorded diagnoses follow it.

## Goals / Non-Goals

**Goals:**
- Less model time per diagnosis with the same root causes.

**Non-Goals:**
- Changing the diagnosis prompt or the evidence.
- Writing the merchant reply without a model.

## Decisions

1. Strict parsing: all three parts, once, in order, or the full call. A wrong split would be worse than a slow one.
2. Text is copied, not shortened, so it cannot change meaning. `[n]` markers are dropped as before.
3. Whether a customer was charged comes from the payment's status. When the prompt only asked for it, the model told a
   merchant that the captured pay_W3bh42 was not charged, in 3 of 3 recorded diagnoses. Without a payment it must not say.
4. The reply rules say what the reply leaves out; `SafeReply` still checks every reply.

## Risks / Trade-offs
- The model no longer restates the diagnosis before the reply, so it explains internal causes more often → the filter
  replaces them; replies are read by hand.
