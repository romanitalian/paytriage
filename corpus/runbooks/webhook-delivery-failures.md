---
title: Webhook delivery failures to a merchant
doc_type: runbook
updated: 2026-08-27
owner: payments-oncall
tags: [webhook, "502", "503", retries, dispatcher, merchant]
---

# Webhook delivery failures to a merchant

## When to use

- A merchant reports missing payment notifications, or
- Alert `webhook_failure_rate_high` for one merchant, or
- `webhook-dispatcher` queue depth keeps growing.

## How delivery works

The `webhook-dispatcher` POSTs each event to the merchant's endpoint and expects a 2xx within 10 s.
On failure it retries at 30 s, 2 m, 10 m, 30 m, 1 h, 2 h, 4 h, 8 h and 16 h after the first attempt
(10 attempts over about 31 hours). Each merchant gets at most 20 deliveries in flight. An endpoint that
fails 100 % of deliveries for 24 hours is paused automatically and the merchant is emailed.

Payments themselves are not affected: authorization and capture continue. Only the notifications are late.

## Diagnose

1. Look at the failing `webhook.attempt` / `webhook.failed` events for the merchant. Note the HTTP status.
   | Status | Usual cause |
   |---|---|
   | 401 / 403 | Merchant rotated their webhook secret or IP allowlist and forgot Acme Pay's addresses |
   | 404 | Endpoint URL changed on the merchant side |
   | 500 | Bug in the merchant's handler |
   | 502 / 503 / 504 | Merchant's endpoint or its load balancer is down, often right after a merchant deploy |
   | timeout | Handler does slow work synchronously; it should acknowledge first and process later |
2. Check whether only one merchant fails. If many merchants fail at once, the problem is ours: check
   `webhook-dispatcher` health and egress (go to "Our side").
3. Check the queue for that merchant. With 20 slots in flight and long timeouts, a broken endpoint
   makes retries pile up: new events wait behind old retries. This is a **retry storm**; it delays
   delivery for that merchant only.

## Mitigate

1. Tell the merchant: status code, first failure time, and that events are queued, not lost.
2. If the merchant needs time to fix it, **pause** their endpoint (admin console → Webhooks → Pause).
   Paused events are kept for 72 hours and replayed when the endpoint is resumed.
3. When the merchant confirms the fix, **resume** and watch the first deliveries succeed.
   Replay is ordered by event time; expect a burst. Ask the merchant to handle duplicates by event id —
   at-least-once delivery means the same event may arrive twice.
4. Do not raise the concurrency limit for one merchant to drain faster without asking them; a burst
   can knock over an endpoint that just recovered.

## Our side

If many merchants fail together: check `webhook-dispatcher` pods, DNS resolution errors, and the egress
proxy. Our outbound IP addresses are published to merchants; a change there breaks every allowlist.

## Severity

SEV3 for one merchant. SEV2 if a top-10 merchant is affected for more than an hour or many merchants fail.
