---
title: On-call escalation and handover
doc_type: runbook
updated: 2026-08-20
owner: payments-oncall
tags: [on-call, escalation, handover, paging, teams]
---

# On-call escalation and handover

## Who to page

| Problem area | Team | How |
|---|---|---|
| `gateway`, API keys, idempotency | API platform | page "api-platform" |
| `router`, acquirer mappings, timeouts | Routing | page "routing" |
| `threeds-service`, 3DS provider | Authentication | page "authn" |
| `webhook-dispatcher` | Integrations | page "integrations" |
| `ledger`, `recon`, payouts | Ledger | page "ledger"; finance for payout decisions |
| `card-updater` | Platform | page "platform" |
| Fraud waves, chargebacks | Risk | business hours; page "risk" for SEV1 only |
| Merchant suspensions, contracts | Account management | business hours |

Page a team when the fix needs their system or their approval. Don't page for questions the runbooks answer.

## External

Acquirer and 3DS provider support desks are reached through their partner portals (see "Acquirers —
routing, limits and contacts"). Always open a case even when you also call: the case number is needed
for the postmortem.

## Handover

At the end of a shift write a handover note with:

1. Open incidents and their state.
2. Temporary changes still in place (failover turned on, endpoints paused, acquirer drained, rate limits) —
   each with who changed it and when it should be undone.
3. Anything promised to a merchant.

Temporary changes that nobody remembers are the most common cause of the next incident.
