---
title: "PM-2026-01: ledger database failover lost capture writes, payouts delayed"
doc_type: postmortem
updated: 2026-01-21
owner: payments-oncall
tags: [ledger, database, failover, recon, payouts, sev2]
---

# PM-2026-01: ledger database failover lost capture writes, payouts delayed

**Severity**: SEV2 · **Date**: 2026-01-15 · **Duration**: writes failed for 9 minutes; payouts one day late

## Summary

A planned failover of the ledger database took 9 minutes instead of 30 seconds. Captures accepted by the
acquirers in that window were not written to the ledger. The retry consumer existed but had been
disabled during an earlier migration and nobody re-enabled it. The next morning `recon` reported 1 870
captures "missing in ledger" for `northbank` and blocked its payouts.

## Impact

- Payouts for merchants settling through `northbank` sent one business day late.
- No money lost: the captures were real and were recorded the next day.

## Timeline (UTC)

- 21:30 Planned ledger database failover starts; writes fail with `connection_refused`.
- 21:39 Database available again.
- 07:00 (next day) `recon` reports the mismatch; payouts for `northbank` blocked.
- 07:40 Ledger team finds the retry consumer disabled; enables it; backlog replayed by 08:55.
- 09:30 `recon` re-run is clean; payouts sent the following day because the bank cut-off had passed.

## Action items

- Alert if the ledger retry consumer is not running (done).
- Planned database failovers require a check that write retries are active (done).
- Runbook "Ledger write failures" (done).
