---
title: Acquirer failover and drain
doc_type: runbook
updated: 2026-09-18
owner: payments-oncall
tags: [failover, drain, router, acquirer, routing, "91", "96"]
---

# Acquirer failover and drain

Two levers move traffic away from a degraded acquirer. Use the smallest one that works.

## Failover (per merchant)

`router.failover = on` (admin console → merchant → Routing) makes the router retry a payment on the
merchant's secondary acquirer when the first attempt **times out or returns 91/96**.

- It never retries issuer declines (05, 51, 54 …): a second acquirer would get the same answer from the same issuer.
- It adds latency: the customer waits for the first timeout plus the second attempt.
- It needs a secondary acquirer for the currency. PLN has none, so PLN merchants cannot fail over.
- The event history shows two `payment.authorization_requested` events, `attempt` 1 and 2.

Turn it on for the merchants that are hurting most, check the 91 rate drops for them within 5 minutes,
then widen to more merchants if needed.

## Drain (whole acquirer)

`acquirer.mode = drain` (admin console → Acquirers) stops new payments going to the acquirer. Payments
already in flight finish normally. Use drain when the acquirer is down for every merchant, not just slow.

- Only currencies with another acquirer can move. Draining `kestrel` stops PLN payments entirely —
  this needs the incident commander's approval and a merchant notice.
- Check the remaining acquirers' capacity before draining: `bluefin` rate-limits at 400 authorizations per second.

## Going back

1. Watch the acquirer's timeout rate on the provider status board for 15 minutes after it recovers.
2. Set `acquirer.mode = active` first, then turn failover off merchant by merchant.
3. Leave failover on where the merchant asked for it; note it on the merchant's account.

## Don't

- Don't use failover as a permanent setting for everyone; it hides acquirer problems and slows declines.
- Don't change acquirer timeouts during an incident; that is a reviewed router config change.
