---
title: Spike of expired-card declines (code 54) on subscriptions
doc_type: runbook
updated: 2026-07-15
owner: payments-oncall
tags: ["54", expired-card, subscriptions, recurring, card-updater]
---

# Spike of expired-card declines (code 54) on subscriptions

## When to use

Response code 54 on recurring payments rises well above normal, typically on the first days of a month
when most subscriptions renew. Normal level: under 1 % of recurring payments.

## Background

Merchants with subscriptions store cards with Acme Pay. Cards expire; the `card-updater` job runs nightly
and asks the card schemes' account updater for new expiry dates and numbers of reissued cards. If it works,
renewals use the fresh card and expired-card declines stay low. If it stops, the stored cards go stale and
the first big renewal day produces a spike of 54.

## Diagnose

1. Confirm the spike is on **recurring** payments (`recurring = true`), not on one-off payments.
   One-off 54s are customers typing an old card and are not an incident.
2. Check the `card-updater` job: last successful run, number of cards updated per run.
   A run that "succeeds" with 0 updates is a failure in disguise — normal is thousands per night.
3. Check its logs for upstream authentication errors (`401 from account updater`, expired client
   certificate or credential). The job retries the next night but does not alert on its own.
4. Check which merchants are hit: merchants with the most subscriptions renewing that day.

## Mitigate

1. Fix the `card-updater` credential or certificate, then run the job manually (`card-updater run --now`).
2. After the run, merchants can retry the declined renewals. Their dunning logic usually retries
   in 1–3 days; tell them the fix time so retries after it succeed.
3. Do not retry 54 declines on the old card details — they will fail again and count against
   the merchant's decline ratio with the schemes.

## Prevention

Alert if `card-updater` updates fewer than 500 cards in a run, or has not succeeded for 36 hours.
