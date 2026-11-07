---
title: Gateway latency and 5xx errors
doc_type: runbook
updated: 2026-09-09
owner: payments-oncall
tags: [gateway, latency, "500", "503", api, deploy, database]
---

# Gateway latency and 5xx errors

## When to use

Alert `gateway_p95_latency_high` (p95 above 2 seconds for 5 minutes, excluding the acquirer call) or
`gateway_5xx_rate_high` (above 1 % for 5 minutes).

## Severity

5xx on `POST /v1/payments` for many merchants is **SEV1**: merchants cannot take payments.
Latency without errors is SEV2.

## Diagnose

1. **Recent deploy?** Check the `gateway` deploy log for the last hour. If the problem started within
   minutes of a deploy, roll back first and investigate after.
2. **Which endpoints?** Errors only on `POST /v1/payments` and `capture` point at the router or acquirers;
   errors on every endpoint, including `GET`, point at the gateway itself or its database.
3. **Database**: check connection pool saturation (`pool_wait_seconds`) and slow queries on the payments
   database. A long-running migration or a missing index after a deploy is the usual suspect.
4. **Idempotency store**: if it is slow, every `POST` waits on the key lookup. Check its latency panel.
5. **Traffic spike**: one merchant sending far more traffic than usual (a bug in their retry loop, or a bot)
   can saturate the gateway. Check requests per merchant.

## Mitigate

- Roll back the last deploy if it correlates.
- For a single noisy merchant, apply the per-merchant rate limit (admin console → merchant → Limits) and tell them.
- Scale the gateway horizontally if CPU-bound; this does not help if the database is the bottleneck.

## Communicate

Post a status update within 15 minutes for SEV1. Merchants see 5xx directly, so they will notice before you do.
