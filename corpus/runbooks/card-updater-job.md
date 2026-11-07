---
title: card-updater job operations
doc_type: runbook
updated: 2026-07-15
owner: payments-oncall
tags: [card-updater, subscriptions, stored-cards, account-updater, "54", job]
---

# card-updater job operations

## What it does

`card-updater` runs every night at 01:00 UTC. It sends the stored cards that expire this month or next
to the card schemes' account updater and saves the answers: new expiry dates, new numbers for reissued
cards, and "closed account" flags. A normal run updates several thousand cards.

## Health checks

| Check | Healthy | Unhealthy |
|---|---|---|
| Last successful run | within 26 hours | older than 36 hours |
| Cards updated per run | 2 000 – 8 000 | under 500 |
| Upstream errors | none | `401` or `certificate expired` from the account updater |

A run that finishes "successfully" with zero updates is a failure: the job treats an empty upstream answer as success.

## Run it manually

```
card-updater run --now            # full run
card-updater run --now --dry-run  # shows what would be requested, sends nothing
```

A manual run takes 20–40 minutes and is safe to repeat.

## Credentials

The job authenticates to the account updater with a client certificate that expires every 12 months.
The renewal is a platform-team task with a calendar reminder 30 days ahead. An expired certificate gives
`401` on every request.

## Impact when it stops

Stored cards go stale. The next large renewal day — usually the 1st of the month — shows a spike of
code 54 (expired card) on recurring payments. See "Spike of expired-card declines".
