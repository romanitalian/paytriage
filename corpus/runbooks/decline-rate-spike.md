---
title: Approval rate drop — first triage
doc_type: runbook
updated: 2026-09-25
owner: payments-oncall
tags: [approval-rate, decline, triage, alert]
---

# Approval rate drop — first triage

Start here when an approval-rate alert fires and you don't yet know why. The alert fires when the
approval rate for a merchant or an acquirer drops more than 10 points below its 7-day baseline
for 10 minutes.

## Slice the declines (5 minutes)

Break the declines of the last hour down by:

1. **Acquirer** — one acquirer only? → likely the acquirer. See "Acquirer timeouts and code 91 spikes".
2. **Response code** — the dominant code tells you where to look:
   | Dominant code | Look at |
   |---|---|
   | 91 / 96 | Acquirer or network → "Acquirer timeouts" |
   | 54 on recurring | Stored cards → "Expired-card declines" |
   | 05 / 59 on one merchant | Traffic change or fraud → "Fraud and bot traffic" |
   | 65 | Missing strong customer authentication → check whether 3DS was disabled |
   | 30 / 13 | Request format → recent deploy of `gateway` or `router`, or a merchant integration change |
   | No code, status `abandoned` | 3DS challenges → "3-D Secure challenge timeouts" |
3. **Merchant** — one merchant only? → their traffic or integration changed. Ask what they released.
4. **Card country / BIN** — one issuing country or bank? → issuer outage; nothing to fix on our side,
   tell merchants and wait.

## Decide severity

- Platform-wide approval below 50 %: SEV1.
- One acquirer or one top-10 merchant: SEV2.
- One small merchant with a workaround: SEV3.

## Communicate

Post in the incident channel within 15 minutes: what is affected, since when, dominant code,
suspected area, next update time. Even "still investigating" is an update.

## Don't

- Don't turn on failover for issuer declines; it only helps timeouts and 91/96.
- Don't page the acquirer for issuer declines (05, 51, 54); they will just forward them.
