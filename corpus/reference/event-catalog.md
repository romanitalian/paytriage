---
title: Payment event catalog
doc_type: reference
updated: 2026-09-30
owner: payments-oncall
tags: [events, payment, webhook, threeds, refund, lifecycle]
---

# Payment event catalog

Every change to a payment is recorded as an event. Events are stored in order and are what
`list_events` returns. The same events are delivered to merchants as webhooks.

## Payment lifecycle

```
payment.created
  → payment.authorization_requested
      → threeds.challenge_started → threeds.completed | threeds.timeout     (only when 3DS challenges)
  → payment.authorized | payment.declined | payment.abandoned
  → payment.captured                                                        (merchant capture or auto-capture)
  → payment.refunded                                                        (zero or more, partial allowed)
```

## Events

| Event | Meaning | Key fields |
|---|---|---|
| `payment.created` | Merchant called `POST /v1/payments` | `amount`, `currency`, `merchant_id`, `idempotency_key` (may be empty), `order_ref` |
| `payment.authorization_requested` | Router sent the authorization to an acquirer | `acquirer`, `attempt` (2 when failover retried) |
| `threeds.challenge_started` | Customer was shown the issuer's challenge | `threeds_provider` |
| `threeds.completed` | Challenge finished | `result`: `authenticated` / `failed` |
| `threeds.timeout` | No result within 10 minutes | — |
| `payment.authorized` | Acquirer approved | `acquirer_ref`, `response_code` = 00 |
| `payment.declined` | Acquirer or issuer declined | `response_code`, `raw_code` |
| `payment.abandoned` | 3DS never completed; no authorization attempted | — |
| `payment.captured` | Funds captured | `amount` (can be lower than authorized) |
| `payment.voided` | Authorization cancelled before capture | — |
| `payment.refunded` | Refund settled by the acquirer | `refund_id`, `amount` |
| `refund.created` / `refund.submitted` / `refund.settled` | Refund progress | `refund_id`, `arn` once settled |
| `webhook.attempt` | One delivery attempt to the merchant endpoint | `event_id`, `attempt`, `http_status` or `timeout` |
| `webhook.delivered` | Merchant answered 2xx | `event_id`, `attempt` |
| `webhook.failed` | All 10 attempts failed, or the endpoint is paused | `event_id` |

## Reading an event history

- Two `payment.authorization_requested` events with different acquirers mean failover retried the payment.
- `threeds.challenge_started` followed by `threeds.timeout` exactly 10 minutes later, with nothing in
  between, usually means the challenge never rendered in the customer's browser.
- A `payment.captured` without a matching `webhook.delivered` means the merchant was not notified,
  even though the money moved.
- Events never change once written. Corrections are new events.
