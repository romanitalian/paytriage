---
title: "PM-2025-03: kestrel maintenance overran, PLN payments declined with 91"
doc_type: postmortem
updated: 2025-03-14
owner: payments-oncall
tags: [kestrel, timeout, "91", maintenance, pln, sev2]
---

# PM-2025-03: kestrel maintenance overran, PLN payments declined with 91

**Severity**: SEV2 · **Date**: 2025-03-11 · **Duration**: 47 minutes (02:05–02:52 UTC)

## Summary

`kestrel`'s weekly maintenance ran longer than announced. Its authorization latency rose above our
timeout, which was then 15 seconds, so the router cut off answers that would have arrived and recorded
them as code 91. About 30 % of PLN payments in the window were declined.

## Impact

- ~2 100 PLN payments declined with 91; no customer was charged.
- EUR payments routed to `kestrel` as secondary were unaffected (none used it that night).
- 4 merchants opened tickets; two large PLN merchants asked for a written explanation.

## Timeline (UTC)

- 02:00 Maintenance starts as announced.
- 02:05 `kestrel` p95 latency passes 15 s; 91 rate climbs.
- 02:18 Alert `acquirer_timeout_rate_high` fires; on-call acknowledges.
- 02:31 On-call confirms only `kestrel` is affected; opens a case with kestrel support.
- 02:40 kestrel confirms the maintenance overran.
- 02:52 Latency back to normal; 91 rate at baseline.

## Root cause

Our 15-second timeout for `kestrel` was below its p95 latency during maintenance (about 18 seconds).
There was no secondary acquirer for PLN, so failover could not help.

## What went well / poorly

- Well: the alert fired; the acquirer confirmed quickly.
- Poorly: 13 minutes to alert; nobody had checked the maintenance calendar; no runbook for acquirer timeouts.

## Action items

- Raise the `kestrel` timeout from 15 s to **20 s** (done 2025-03-20).
- Write the runbook "Acquirer timeouts and code 91 spikes" (done).
- On-call checks the kestrel partner portal every Monday for maintenance notices (done).
- Evaluate a secondary acquirer for PLN (open).
