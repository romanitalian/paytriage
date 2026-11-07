---
title: "PM-2026-02: card-testing attack on a small merchant"
doc_type: postmortem
updated: 2026-02-27
owner: payments-oncall
tags: [fraud, card-testing, bots, velocity, "14", "05", sev2]
---

# PM-2026-02: card-testing attack on a small merchant

**Severity**: SEV2 · **Date**: 2026-02-22 · **Duration**: about 4 hours

## Summary

Card testers used the checkout of a small donation merchant to test stolen card numbers: about 38 000
attempts of 1 EUR in four hours, from rotating IP addresses. Most were declined (14 invalid card number,
05, 59); about 900 were approved. The merchant's decline ratio put it at risk with the card schemes.

## Impact

- ~900 approved test payments, later disputed as fraud; the merchant covered the chargebacks.
- `northbank` contacted Acme Pay about the decline ratio.

## Timeline (UTC)

- 01:10 Attempts start; approval-rate alert for the merchant fires at 01:25.
- 01:40 On-call sees small identical amounts and thousands of distinct cards; suspects card testing.
- 02:30 Risk team on call forces 3DS for the merchant; approvals drop to near zero.
- 05:05 Attack stops after IP blocklist entries.

## Root cause

The merchant's checkout had no CAPTCHA or rate limit, and Acme Pay had only one velocity profile, tuned for
large merchants.

## Action items

- New `velocity = strict` profile per merchant: limits per card, IP and device per hour (done).
- On-call may force 3DS (`threeds = always`) without waiting for the risk team (done).
- Runbook "Fraud and bot traffic on a merchant" (done).
