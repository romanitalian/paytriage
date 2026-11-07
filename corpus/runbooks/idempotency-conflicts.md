---
title: Idempotency key conflicts (409)
doc_type: runbook
updated: 2026-04-02
owner: payments-oncall
tags: [idempotency, "409", gateway, retries, api]
---

# Idempotency key conflicts (409)

## How idempotency works

Merchants send an `Idempotency-Key` header on `POST /v1/payments` and `POST /v1/refunds`.
The `gateway` stores each key for **24 hours** with a fingerprint of the request body.

| Same key arrives again with… | Gateway answer |
|---|---|
| the same body | the original response, replayed; no new payment |
| a different body | `409 idempotency_conflict` |
| the same body while the first request is still running | `409 request_in_progress` — retry after a second |

Without a key, every request creates a new payment. That is how client retries cause double charges.

## When to use this runbook

A merchant reports many 409 responses, or the 409 rate on the gateway rises.

## Diagnose

1. Check which 409 it is (`idempotency_conflict` or `request_in_progress`).
2. `request_in_progress` spikes: payments are slow (often an acquirer incident), and the merchant
   retries before the first attempt finished. The fix is on the acquirer side; the 409s are protecting the merchant.
3. `idempotency_conflict` on one merchant: the merchant reuses keys across different orders
   (for example a key per customer instead of per order). Ask them to generate one key per order.
4. `idempotency_conflict` on many merchants at once, right after a `gateway` deploy: suspect our
   fingerprinting (field order, number formatting). Roll the gateway back and escalate.

## Don't

Don't ask merchants to drop the idempotency key to "get rid of the 409s". That trades errors for double charges.
