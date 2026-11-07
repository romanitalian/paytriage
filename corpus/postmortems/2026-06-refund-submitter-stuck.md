---
title: "PM-2026-06: refund submitter stuck after queue failover, refunds pending for 3 days"
doc_type: postmortem
updated: 2026-06-29
owner: payments-oncall
tags: [refund, ledger, queue, pending, sev2]
---

# PM-2026-06: refund submitter stuck after queue failover, refunds pending for 3 days

**Severity**: SEV2 · **Date**: 2026-06-20 → 2026-06-23 · **Duration**: 3 days until noticed

## Summary

After a routine failover of the message queue, the refund submitter in the `ledger` service kept a
connection to the old queue node and stopped receiving work. It reported healthy. Refunds created in the
API stayed in `refund.created` and were never sent to acquirers.

## Impact

- ~2 600 refunds delayed by up to 3 days; customers complained to merchants, some opened disputes
  ("credit not processed").

## Detection

A merchant asked why refunds were "pending" for three days. There was no alert on refund age.

## Root cause

The submitter's health check tested only that the process was alive, not that it was consuming.
The queue client did not reconnect after failover.

## Resolution

Restarting the submitter (safe: idempotent per refund id) sent the backlog within 40 minutes.

## Action items

- Alert when any refund stays in `refund.created` for more than 2 hours (done).
- Health check includes "consumed a message in the last 10 minutes when the queue is not empty" (done).
- Runbook "Refund failures" section "Refunds stuck in pending" (done).
