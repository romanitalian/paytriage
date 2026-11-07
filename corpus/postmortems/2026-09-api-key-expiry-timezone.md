---
title: "PM-2026-09: API keys with an expiry date rejected a day early"
doc_type: postmortem
updated: 2026-09-16
owner: payments-oncall
tags: [api-key, "401", key_expired, gateway, timezone, sev2]
---

# PM-2026-09: API keys with an expiry date rejected a day early

**Severity**: SEV2 · **Date**: 2026-09-11 · **Duration**: 3 hours 15 minutes

## Summary

API keys can be created with an expiry date. A `gateway` change compared that date with the current time
in the server's local time zone instead of UTC, so keys expiring "on 2026-09-12" were rejected from
22:00 UTC on 2026-09-11 with `401 key_expired`.

## Impact

- 6 merchants with expiring keys could not create payments for up to 3 hours; for two of them this
  stopped all sales.

## Timeline (UTC)

- 22:00 First `401 key_expired` for keys that should be valid.
- 22:35 A merchant reports it; on-call checks the key's expiry in the admin console and finds a mismatch.
- 23:10 Gateway team confirms the time-zone bug; temporary fix: extend the affected keys by one day.
- 01:15 Fixed release deployed.

## Action items

- All expiry checks use UTC; a lint rule rejects local-time comparisons in the gateway (done).
- Email merchants 14 and 3 days before a key expires (done).
- Runbook "Merchant API authentication errors" lists `key_expired` (done).
