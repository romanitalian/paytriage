---
title: Refund failures
doc_type: runbook
updated: 2026-06-30
owner: payments-oncall
tags: [refund, ledger, "422", acquirer]
---

# Refund failures

## When to use

A merchant reports that `POST /v1/refunds` fails, or refunds stay `pending` for more than 24 hours.

## Common API errors

| Response | Meaning | What the merchant should do |
|---|---|---|
| `422 payment_not_captured` | The payment is only authorized | Cancel (void) the authorization instead of refunding |
| `422 amount_exceeds_captured` | Sum of refunds would exceed the captured amount | Check earlier partial refunds |
| `422 refund_window_expired` | Payment captured more than 180 days ago | Pay the customer back outside the card network |
| `409 idempotency_conflict` | Same `Idempotency-Key` reused with a different body | Use a new key per refund |
| `502 acquirer_unavailable` | Acquirer did not accept the refund | Safe to retry with the same key |

## Refunds stuck in `pending`

1. Check the refund's events: `refund.created` → `refund.submitted` → `refund.settled`.
2. Stuck before `refund.submitted`: our side. Check `ledger` logs for the refund id and the refund
   submission queue. Restarting the submitter is safe; it is idempotent per refund id.
3. Stuck after `refund.submitted`: the acquirer has it. Acquirers settle refunds in daily batches;
   up to 2 business days is normal. After that, ask the acquirer with the refund id and our submission time.

## What to tell customers (through the merchant)

Once a refund is `settled`, it takes 5–10 business days to appear on the card statement. That delay is
on the issuer's side and nobody at Acme Pay can speed it up. The merchant can share the refund's
acquirer reference number (ARN) so the customer's bank can trace it.
