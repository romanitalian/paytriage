---
title: Acme Pay API — Webhooks
doc_type: api
updated: 2026-08-27
owner: integrations
tags: [api, webhooks, signature, retries, events]
---

# Acme Pay API — Webhooks

Acme Pay sends events (see "Payment event catalog") to the HTTPS endpoint configured in the merchant
dashboard, as `POST` with a JSON body:

```json
{"id": "evt_…", "type": "payment.captured", "created": 1760000000, "data": {"payment": {"id": "pay_…"}}}
```

## Responding

Answer with any 2xx within **10 seconds**. Do heavy work after answering; slow handlers time out and are retried.

## Retries

Failed deliveries (non-2xx or timeout) are retried at 30 s, 2 min, 10 min, 30 min, 1 h, 2 h, 4 h, 8 h and
16 h after the first attempt — 10 attempts in about 31 hours. Each merchant has at most 20 deliveries in
flight. An endpoint failing every delivery for 24 hours is paused and the merchant is emailed; paused
events are kept for 72 hours and delivered on resume.

Delivery is **at least once**: the same event can arrive more than once. Deduplicate by `id`.
Order is not guaranteed between different payments.

## Verifying signatures

Header: `Acme-Signature: t=<unix seconds>,v1=<hex HMAC-SHA256>`.

1. Take the raw request body bytes — do not parse and re-serialize them.
2. Compute HMAC-SHA256 over `<t>.<raw body>` with the endpoint's webhook secret.
3. Compare with `v1` using a constant-time comparison.
4. Reject if `t` is more than 5 minutes from your clock.

Secrets are rotated in the dashboard; "rotate with overlap" keeps the old secret valid for 24 hours.

## Source addresses

Webhooks come from the published list of Acme Pay outbound IP addresses. Changes are announced 30 days
ahead, with a period when both old and new addresses are used.
