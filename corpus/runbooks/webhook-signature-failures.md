---
title: Merchant cannot verify webhook signatures
doc_type: runbook
updated: 2026-08-27
owner: payments-oncall
tags: [webhook, signature, hmac, secret, "401", rotation]
---

# Merchant cannot verify webhook signatures

## How signing works

Every webhook carries a header `Acme-Signature: t=<unix seconds>,v1=<hex>` where `v1` is
HMAC-SHA256 over `"<t>.<raw request body>"` with the merchant's webhook secret. Merchants should reject
deliveries whose timestamp is more than 5 minutes old.

## Symptoms

The merchant's endpoint answers 401 or 400 to our deliveries, and `webhook.attempt` events show those
statuses. Payments are unaffected; notifications pile up and retry (see "Webhook delivery failures").

## Common causes

| Cause | Tell-tale sign |
|---|---|
| Secret rotated in the dashboard, old secret still in the merchant's config | Failures start exactly at the rotation time |
| Merchant parses and re-serializes JSON before computing the HMAC | Fails for every event; signature must use the raw body bytes |
| Test-mode secret used in live | Fails since go-live |
| Server clock drift on the merchant side | Fails intermittently with "timestamp too old" |

## What to do

1. Find when failures started and compare with the merchant's secret rotation time (admin console → Webhooks → History).
2. Tell the merchant the cause from the table. After a rotation, the old secret stays valid for 24 hours
   if they used "rotate with overlap"; if not, they need the new secret now.
3. Once they fix it, the queued deliveries go through on the next retry; no replay needed unless the endpoint was paused.

Never send a webhook secret to a merchant by email or chat; they copy it from their dashboard.
