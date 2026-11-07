---
title: Fraud and bot traffic on a merchant (card testing)
doc_type: runbook
updated: 2026-08-11
owner: payments-oncall
tags: [fraud, card-testing, bots, "05", "59", "14", velocity]
---

# Fraud and bot traffic on a merchant (card testing)

## When to use

One merchant shows a sudden rise in payment attempts together with a rise in 05, 14 or 59 declines,
while its other numbers (average amount, countries) look strange. Card testers use small merchants
to check whether stolen card numbers work.

## Signs of card testing

- Many attempts with **small amounts** (often under 2 EUR) in a short time.
- Many **different cards**, few or no repeat customers, often from one IP range or one device fingerprint.
- High share of 14 (invalid card number) and 05 / 59.
- Attempts outside the merchant's normal hours or countries.

## Mitigate

1. Tell the merchant now; they usually don't know. Ask them to add a CAPTCHA or rate limit on their checkout.
2. Turn on the stricter velocity profile for the merchant (admin console → Risk → `velocity = strict`):
   limits attempts per card, per IP and per device per hour.
3. Force 3DS for the merchant temporarily (Risk → `threeds = always`). Card testers rarely pass a challenge.
4. If attempts continue at high volume, block the offending IP ranges at the gateway (Risk → Blocklist).
   Blocklist entries expire after 7 days unless renewed.

## Why it matters

Acquirers and card schemes monitor decline ratios and fraud ratios per merchant. A card-testing attack
can push a merchant into a scheme monitoring program, with fines. Act within the hour.

## Don't

Don't refund or reverse the few approved test payments on your own; the merchant decides, and approved
test payments are usually tiny and followed by chargebacks the merchant must handle.
