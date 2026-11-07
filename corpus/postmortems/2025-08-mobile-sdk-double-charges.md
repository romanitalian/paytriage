---
title: "PM-2025-08: mobile SDK retries without idempotency key caused double charges"
doc_type: postmortem
updated: 2025-08-22
owner: payments-oncall
tags: [duplicate, double-charge, idempotency, mobile, sdk, sev1]
---

# PM-2025-08: mobile SDK retries without idempotency key caused double charges

**Severity**: SEV1 · **Date**: 2025-08-18 · **Duration**: about 3 hours until mitigated

## Summary

A merchant's iOS app, built on version 2 of the Acme Pay mobile SDK, retried `POST /v1/payments`
when its own 10-second network timeout fired. SDK v2 did not send an `Idempotency-Key`, so each retry
created a second payment. During a period of slow acquirer responses, 312 customers were charged twice.

## Impact

- 312 duplicate captured payments for one merchant, total ~EUR 18 000; all refunded within 48 hours.
- Several hundred customer complaints to the merchant; 41 chargebacks opened before the refunds landed.

## Timeline (UTC)

- 13:10 `northbank` latency rises to 9–12 s (unrelated network issue on their side).
- 13:12 Duplicate pairs start: same card, amount and `order_ref`, 10–11 seconds apart.
- 15:40 Merchant reports customer complaints; on-call finds the pairs.
- 16:05 Merchant disables in-app retries via remote config; duplicates stop.

## Root cause

The client retried a non-idempotent request. The gateway behaved correctly: two requests without a key are
two payments. Contributing: the SDK's timeout (10 s) was shorter than our authorization time under load.

## Action items

- Mobile SDK v3 generates and sends an `Idempotency-Key` per checkout by default (done, 2025-09).
- Monitor duplicate pairs (same card fingerprint, amount, `order_ref` within 5 minutes) and alert (done).
- Runbook "Customer charged twice" (done).
- Ask merchants on SDK v2 to upgrade (ongoing).
