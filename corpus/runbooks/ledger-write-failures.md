---
title: Ledger write failures
doc_type: runbook
updated: 2026-02-10
owner: payments-oncall
tags: [ledger, capture, database, recon, consistency]
---

# Ledger write failures

## When to use

Alert `ledger_write_errors` fires, or captures show `payment.captured` in the event history but no ledger entry.

## Why it matters

The ledger is the source of truth for balances and payouts. A capture that the acquirer accepted but the
ledger did not record means money moved without Acme Pay knowing. The next morning `recon` reports it as
"missing in ledger", and that acquirer's payouts are blocked.

## Diagnose

1. Check `ledger` logs for the error class: `deadlock_detected`, `connection_refused`, `disk_full`,
   or `constraint_violation`.
2. `connection_refused` or a failover of the ledger database: writes are retried from the event stream
   for 6 hours; check that the retry consumer is running and its lag is falling.
3. `constraint_violation`: a bug, usually after a `ledger` deploy. Retries will not fix it. Roll back.
4. Count affected payments: captures in the window without ledger entries.

## Mitigate

1. Restore the ledger database or roll back the deploy.
2. Let the retry consumer replay the capture events. It is idempotent per payment id.
3. Verify the count of missing entries reaches zero before the `recon` run at 07:00 UTC.
4. If it cannot reach zero before `recon`, tell finance: payouts for the affected acquirer will be late.

## Don't

Never insert or edit ledger rows by hand. Every correction is a new entry made by the ledger team.
