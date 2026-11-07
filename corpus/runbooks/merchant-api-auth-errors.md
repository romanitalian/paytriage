---
title: Merchant API authentication errors (401 / 403)
doc_type: runbook
updated: 2026-05-19
owner: payments-oncall
tags: [api, "401", "403", api-key, gateway, merchant]
---

# Merchant API authentication errors (401 / 403)

## When to use

A merchant's calls to `api.acmepay.example` fail with 401 or 403, so they cannot create payments.
This stops all their sales; treat it as SEV2 for a large merchant.

## What the errors mean

| Response | Meaning |
|---|---|
| `401 invalid_api_key` | Key missing, mistyped, or revoked |
| `401 key_expired` | Key past its expiry date (keys can be issued with one) |
| `403 ip_not_allowed` | Merchant enabled an IP allowlist and is calling from another address |
| `403 test_key_in_live` | A `sk_test_` key used against the live environment, or the reverse |
| `403 merchant_suspended` | Merchant suspended by risk or finance — do not lift this yourself |

## Diagnose

1. Check `gateway` logs for the merchant id and the error code. The logs show the key prefix
   (`sk_live_ab12…`), never the full key. Never ask a merchant to send you their full key.
2. If the merchant rotated keys recently: are they still using the old one in some service?
3. If many merchants get 401 at once, it is ours: check the `gateway` deploy and the key store.

## Mitigate

1. Wrong or revoked key: the merchant creates a new key in their dashboard. On-call cannot see or
   resend keys.
2. IP allowlist: the merchant adds their new egress addresses in the dashboard. Changes apply in about a minute.
3. Suspension: route to the merchant's account manager; on-call does not reverse suspensions.
