---
title: Authorization holds, captures and voids
doc_type: runbook
updated: 2026-06-12
owner: payments-oncall
tags: [capture, void, authorization, hold, partial-capture]
---

# Authorization holds, captures and voids

## Background

An authorization reserves money on the customer's card (a hold). The merchant then **captures** it
(takes the money) or **voids** it (releases the hold). Acme Pay keeps an authorization open for
**7 days**; after that it expires and the hold is released automatically.

Merchants choose between auto-capture (capture immediately after authorization) and manual capture
(`POST /v1/payments/{id}/capture`, typical for shipping goods).

## Common questions

| Question | Answer |
|---|---|
| "The customer sees a charge but we never captured" | That is the hold. It disappears on void, on capture, or after 7 days — the bank may show it a few days longer |
| "Capture failed with `422 authorization_expired`" | More than 7 days passed. The merchant must create a new payment |
| "Can we capture less than authorized?" | Yes, one partial capture; the rest of the hold is released |
| "Can we capture more?" | No. Create a second payment for the difference |
| "We voided but the customer still sees it" | The release is sent at once; the issuer may take 1–5 business days to show it |

## When it is an incident

- Many captures failing at once with `502 acquirer_unavailable`: treat like an acquirer incident
  (see "Acquirer timeouts"). Captures are safe to retry with the same idempotency key.
- Auto-capture not happening (payments stay `authorized`): check the capture worker in the `ledger`
  service and its queue depth. Holds expire in 7 days, so this is urgent but not instant.
