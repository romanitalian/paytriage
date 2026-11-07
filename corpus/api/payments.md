---
title: Acme Pay API — Payments
doc_type: api
updated: 2026-09-01
owner: api-platform
tags: [api, payments, capture, void, idempotency, rest]
---

# Acme Pay API — Payments

Base URL: `https://api.acmepay.example/v1`. Authentication: `Authorization: Bearer sk_live_…`
(test keys start with `sk_test_`). Amounts are integers in minor units.

## Create a payment

`POST /v1/payments`

Headers: `Idempotency-Key: <unique per order>` — strongly recommended; keys are kept for 24 hours.

| Field | Type | Required | Notes |
|---|---|---|---|
| `amount` | integer | yes | Minor units: 24900 = 249.00 |
| `currency` | string | yes | `EUR`, `GBP`, `PLN`, `SEK` |
| `payment_method` | object | yes | Card token from the checkout SDK; never raw card numbers |
| `capture` | string | no | `automatic` (default) or `manual` |
| `order_ref` | string | no | Merchant's order reference, shown in disputes |
| `recurring` | boolean | no | `true` for merchant-initiated subscription charges |
| `return_url` | string | for 3DS | Where the customer returns after a challenge |

Response `201`: the payment with `id` (`pay_…`), `status`, `decline_code` (ISO 8583, when declined),
and `next_action` (`threeds_challenge` with a redirect URL, when a challenge is needed).

Statuses: `requires_action`, `authorized`, `captured`, `declined`, `abandoned`, `voided`, `refunded`,
`partially_refunded`.

## Retrieve

`GET /v1/payments/{id}` — current state. `GET /v1/payments/{id}/events` — event history (see
"Payment event catalog").

## Capture

`POST /v1/payments/{id}/capture` with optional `amount` (≤ authorized; one partial capture allowed).
Only for `authorized` payments, within 7 days of authorization; after that `422 authorization_expired`.

## Void

`POST /v1/payments/{id}/void` — releases the hold on an `authorized` payment. Captured payments are
refunded instead.

## Retries

Safe to retry with the same `Idempotency-Key` and the same body: the original response is returned.
A different body with the same key returns `409 idempotency_conflict`; a retry while the first request is
still processing returns `409 request_in_progress`.

Recommended client timeout: at least 30 seconds, because authorization can take up to 25 seconds at the acquirer.
