---
title: "PM-2025-09: webhook retry storm after a merchant CDN misconfiguration"
doc_type: postmortem
updated: 2025-09-30
owner: payments-oncall
tags: [webhook, retries, "503", dispatcher, concurrency, sev2]
---

# PM-2025-09: webhook retry storm after a merchant CDN misconfiguration

**Severity**: SEV2 · **Date**: 2025-09-24 · **Duration**: 5 hours 20 minutes

## Summary

A large merchant changed its CDN settings and started answering every webhook with 503. The
`webhook-dispatcher` had no per-merchant concurrency limit at the time, so retries for that merchant
grew to thousands in flight, used up the dispatcher's worker pool, and delayed webhooks for **every**
merchant by up to 40 minutes.

## Impact

- One merchant received no webhooks for 5 hours (queued, delivered later).
- All other merchants saw webhook delays of 10–40 minutes for about 2 hours.
- No payments were affected.

## Timeline (UTC)

- 10:02 Merchant CDN change; deliveries to it fail with 503.
- 10:40 Dispatcher queue depth alert; on-call starts.
- 11:15 On-call identifies one merchant as the source; there is no pause feature yet.
- 12:10 Dispatcher team deploys a hotfix capping that merchant's concurrency.
- 15:22 Merchant fixes the CDN; backlog drains.

## Root cause

No isolation between merchants in the dispatcher: one failing endpoint could consume shared capacity.

## Action items

- Per-merchant concurrency limit of **20** in-flight deliveries (done).
- Endpoint pause and resume in the admin console, paused events kept 72 hours (done).
- Auto-pause after 24 hours of 100 % failures, with an email to the merchant (done).
- Runbook "Webhook delivery failures to a merchant" (done).
