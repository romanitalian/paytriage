---
title: Acme Pay API — Errors
doc_type: api
updated: 2026-09-16
owner: api-platform
tags: [api, errors, "400", "401", "403", "409", "422", "429", "502"]
---

# Acme Pay API — Errors

Errors return JSON: `{"error": {"code": "…", "message": "…", "request_id": "req_…"}}`.
Always log `request_id`; support needs it to find the request.

A **declined** payment is not an error: `POST /v1/payments` returns `201` with `status: declined` and a
`decline_code` (see "Card authorization response codes").

| HTTP | `code` | Meaning | Retry? |
|---|---|---|---|
| 400 | `invalid_request` | Missing or malformed field | No — fix the request |
| 401 | `invalid_api_key` | Key missing, wrong or revoked | No |
| 401 | `key_expired` | Key past its expiry date | No — create a new key |
| 403 | `ip_not_allowed` | Caller's IP not in the merchant's allowlist | No |
| 403 | `test_key_in_live` | Test key used in live, or the reverse | No |
| 403 | `merchant_suspended` | Account suspended | No — contact the account manager |
| 404 | `not_found` | Unknown id | No |
| 409 | `idempotency_conflict` | Same key, different body | No — use a new key for a new request |
| 409 | `request_in_progress` | Same key still processing | Yes, after 1 s |
| 422 | `currency_not_enabled` | Currency not enabled for the account | No |
| 422 | `authorization_expired` | Capture after 7 days | No |
| 422 | `amount_exceeds_captured` | Refund too large | No |
| 422 | `refund_window_expired` | Refund after 180 days | No |
| 422 | `payment_not_captured` | Refund on an authorized-only payment | No — void it |
| 422 | `payment_disputed` | Refund while a dispute is open | No |
| 429 | `rate_limited` | Over the per-merchant rate limit (default 150 authorizations/s) | Yes, after `Retry-After` |
| 500 | `internal_error` | Acme Pay bug | Yes, with the same idempotency key |
| 502 | `acquirer_unavailable` | Acquirer did not answer | Yes, with the same idempotency key |
| 503 | `service_unavailable` | Planned maintenance or overload | Yes, with backoff |

Retry 5xx and 429 with exponential backoff and the **same** `Idempotency-Key`, so a retry can never
create a second payment.
