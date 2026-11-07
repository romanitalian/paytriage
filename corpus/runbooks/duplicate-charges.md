---
title: Customer charged twice (duplicate payments)
doc_type: runbook
updated: 2026-09-02
owner: payments-oncall
tags: [duplicate, double-charge, idempotency, refund, "409"]
---

# Customer charged twice (duplicate payments)

## When to use

A customer or merchant reports two charges for one order, or monitoring flags two captured payments
with the same card fingerprint, amount and merchant order reference within a few minutes.

## First: is it a real double charge?

Many "double charge" reports are not:

| What the customer sees | What it is | Action |
|---|---|---|
| One pending amount + one final charge | Authorization hold that has not dropped yet | Explain; holds drop within 7 days or on capture |
| Charge + refund shown separately | Normal refund flow | Explain timing (refunds take 5–10 business days to appear) |
| Two captured payments in Acme Pay | **Real duplicate** | Continue below |

## Diagnose a real duplicate

1. Find both payments (`get_payment`) and compare: merchant, amount, card fingerprint, `order_ref`,
   creation time, and the `Idempotency-Key` each request carried.
2. Common causes:
   - **Client retry without idempotency key**: the merchant's client timed out waiting for our answer and
     sent the same `POST /v1/payments` again with no `Idempotency-Key`. Two different requests → two payments.
     Tell-tale sign: the payments are seconds apart and the first one succeeded slowly.
   - **Different idempotency keys per retry**: the merchant generates a new key on each attempt, which
     defeats the protection. Same symptom as above.
   - **Customer clicked pay twice**: two separate checkout sessions; usually different `order_ref` or
     a minute or more apart.
   - **Our bug**: same idempotency key, both processed. Very rare; the gateway returns
     `409 idempotency_conflict` when the same key arrives with a different body. If you see two payments
     with the same key, escalate to the gateway team as SEV1.
3. Check the event history (`list_events`) of both payments to confirm both reached `payment.captured`.

## Mitigate

1. Refund the duplicate (the later payment) in full — only the merchant or on-call with merchant approval
   may trigger refunds. paytriage never refunds.
2. Tell the merchant the cause and the fix: send a stable `Idempotency-Key` per order on every retry
   (keys are honored for 24 hours).
3. If many customers are affected at once, treat as SEV1 and check whether one merchant release
   changed their retry logic.
