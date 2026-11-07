---
title: "PM-2026-03: gateway deploy broke idempotency fingerprints, valid retries got 409"
doc_type: postmortem
updated: 2026-03-30
owner: payments-oncall
tags: [gateway, idempotency, "409", deploy, rollback, sev2]
---

# PM-2026-03: gateway deploy broke idempotency fingerprints, valid retries got 409

**Severity**: SEV2 · **Date**: 2026-03-26 · **Duration**: 52 minutes

## Summary

A `gateway` release changed how request bodies are normalized before computing the idempotency
fingerprint: numbers with trailing zeros were serialized differently. Retries that were byte-for-byte the
same as the original request now produced a different fingerprint and were rejected with
`409 idempotency_conflict`.

## Impact

- ~4 300 valid retries rejected across 27 merchants. The original payments had succeeded, so no customer
  was double charged, but merchants could not see the original result and some showed errors to customers.

## Timeline (UTC)

- 14:02 Release deployed.
- 14:20 409 rate alert; on-call checks deploy log.
- 14:41 Rollback started; 14:54 409 rate at baseline.

## Root cause

The fingerprint was computed over a re-serialized body instead of the raw bytes. Tests compared fingerprints
only for bodies produced by our own SDK.

## Action items

- Fingerprint the raw request bytes (done).
- Contract test with retries captured from several merchant integrations (done).
- Runbook "Idempotency key conflicts (409)" lists "many merchants right after a deploy" as a rollback trigger (done).
