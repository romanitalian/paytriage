---
title: Acme Pay API — Refunds
doc_type: api
updated: 2026-06-30
owner: api-platform
tags: [api, refunds, idempotency, arn, rest]
---

# Acme Pay API — Refunds

## Create a refund

`POST /v1/refunds` with `Idempotency-Key` (one per refund).

| Field | Type | Required | Notes |
|---|---|---|---|
| `payment_id` | string | yes | A `captured` or `partially_refunded` payment |
| `amount` | integer | no | Minor units; defaults to the remaining refundable amount |
| `reason` | string | no | `requested_by_customer`, `duplicate`, `fraudulent`, `other` |

Response `201`: refund with `id` (`rf_…`) and `status`.

Rules:
- Total refunds cannot exceed the captured amount (`422 amount_exceeds_captured`).
- Only within 180 days of capture (`422 refund_window_expired`).
- Not for authorized-only payments (`422 payment_not_captured`) — void them instead.
- Not while the payment has an open dispute (`422 payment_disputed`).

## Statuses

| Status | Meaning |
|---|---|
| `pending` | Created; not yet sent to the acquirer, or sent and waiting for settlement |
| `settled` | The acquirer settled it; `arn` (acquirer reference number) is available |
| `failed` | The acquirer rejected it; `failure_reason` explains why |

A refund normally settles within 1–2 business days. After `settled`, it takes the issuer 5–10 business
days to show it on the cardholder's statement. The `arn` lets the cardholder's bank trace it.

## Retrieve

`GET /v1/refunds/{id}` and `GET /v1/payments/{id}` (lists its refunds).
