---
title: New merchant goes live with errors
doc_type: runbook
updated: 2026-05-27
owner: payments-oncall
tags: [onboarding, merchant, routing, currency, configuration, "57", "12"]
---

# New merchant goes live with errors

## When to use

A merchant that went live in the last 14 days has a low approval rate or many API errors from day one.

## Typical causes

| Symptom | Likely cause | Fix |
|---|---|---|
| All payments in one currency fail with `422 currency_not_enabled` | Currency not enabled on the merchant account | Account manager enables it; takes effect at once |
| Many declines with 57 or 12 | Merchant category code (MCC) set wrong, so issuers block the purchase type | Correct the MCC with the acquirer; takes 1–2 business days |
| Payments routed to an acquirer that does not support the currency | Routing table entry missing | Router team adds the entry; meanwhile enable failover if a secondary exists |
| Every payment needs a 3DS challenge, many abandoned | Merchant set `threeds = always` during testing and kept it | Switch to `threeds = risk_based` |
| Webhooks failing with 401 | Merchant verifies signatures with the test-mode secret | Merchant copies the live webhook secret from the dashboard |
| `403 test_key_in_live` | Test API key used against live | Merchant switches to the live key |

## Diagnose

1. Compare the merchant's configuration with the onboarding checklist in the admin console
   (currencies, MCC, routing, 3DS mode, webhook URL).
2. Look at the decline codes of the first 100 live payments; one dominant code usually points at one row above.

## Escalation

Configuration changes on the acquirer side (MCC, merchant ids) go through the account manager, not on-call.
