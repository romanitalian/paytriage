---
title: "PM-2025-11: new bluefin result code stored as 96, merchants saw system errors"
doc_type: postmortem
updated: 2025-11-19
owner: payments-oncall
tags: [bluefin, mapping, "96", "61", router, unmapped_raw_code, sev3]
---

# PM-2025-11: new bluefin result code stored as 96, merchants saw system errors

**Severity**: SEV3 · **Date**: 2025-11-12 · **Duration**: 6 days until fixed

## Summary

`bluefin` started returning a new result string, `BF-LIMIT`, for payments over the cardholder's limit.
The router had no mapping for it and stored it as 96 (system malfunction). Merchants retried those
payments as if they were technical errors, and some enabled failover, which does not help for limit declines.

## Impact

- About 1 % of GBP and SEK payments for 6 days shown with the wrong code (96 instead of 61).
- Extra retries from merchants; no money impact.

## Detection

A merchant asked why 96 rose while the acquirer's status was green. The router logged
`unmapped_raw_code` for every case, but nobody watched that log line.

## Root cause

Acquirer result codes were mapped by a hard-coded table without monitoring for unknown values.
`bluefin` had announced the new code in a partner bulletin that did not reach the routing team.

## Action items

- Map `BF-LIMIT` → 61 (done).
- Alert when `unmapped_raw_code` appears more than 10 times in an hour (done).
- Routing team subscribes to all acquirer partner bulletins (done).
