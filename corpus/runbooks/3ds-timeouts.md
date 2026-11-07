---
title: 3-D Secure challenge timeouts and abandoned payments
doc_type: runbook
updated: 2026-10-02
owner: payments-oncall
tags: [3ds, sca, challenge, timeout, abandoned, arcway, csp]
---

# 3-D Secure challenge timeouts and abandoned payments

## When to use

- `threeds.timeout` share for a merchant rises above 8 % (baseline is about 2 %), or
- A merchant reports customers "stuck on the bank page", or
- Many payments end in status `abandoned`.

## How the flow works

`threeds-service` starts the 3DS2 flow with our 3DS server provider (Arcway since 2026-10-01,
Lumen3DS before). For a challenge, the merchant's checkout page shows the issuer's challenge in an
iframe. If the challenge does not complete within **10 minutes**, the payment ends as `abandoned`
and no authorization is attempted, so there is no decline code.

## Diagnose

1. Is it one merchant or all of them?
   - **All merchants**: the 3DS provider or the card schemes' directory servers. Check
     `provider_status` for the 3DS provider; go to "Provider side".
   - **One merchant**: almost always the merchant's checkout page. Continue.
2. Check what changed for that merchant: a checkout release, a new Content-Security-Policy,
   or the 3DS provider migration.
3. **Content-Security-Policy**: the challenge iframe is served from the 3DS provider's domain.
   If the merchant's CSP `frame-src` (or `child-src`) does not list that domain, browsers block the
   iframe silently, the customer sees a blank area, and every challenge times out. Frictionless
   flows (no challenge) still work, so only part of the traffic fails. This is the first thing to check
   after a provider change, because the domain changes too.
4. Look at the event history of a few abandoned payments: `threeds.challenge_started` followed by
   `threeds.timeout` exactly 10 minutes later and nothing in between means the challenge never rendered.
   A `threeds.completed` with a failed result is different — that is the cardholder failing authentication.

## Mitigate

1. Merchant CSP: send the merchant the provider's current domains for `frame-src`. Fix is on their side;
   it takes effect immediately after their deploy.
2. Ask the merchant to tell affected customers to retry; abandoned payments did not charge anyone.
3. Do not disable 3DS for the merchant to work around it: in the EU that turns challenges into
   issuer declines (often code 65) and shifts fraud liability to the merchant.

## Provider side

If all merchants are affected, check the provider status page and our `threeds-service` error logs
(`acs_unreachable`, `ds_timeout`). Contact the provider's support desk. There is no automatic
fallback to the previous provider.
