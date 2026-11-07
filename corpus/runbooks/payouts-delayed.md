---
title: Merchant payouts delayed
doc_type: runbook
updated: 2026-08-14
owner: payments-oncall
tags: [payouts, settlement, recon, ledger, finance]
---

# Merchant payouts delayed

## When to use

A merchant reports that a payout did not arrive, or the payout job reports that it skipped merchants.

## How payouts work

Payouts are calculated from the `ledger` once a day at 09:00 UTC, after `recon` has matched every
acquirer settlement file. Funds are sent by bank transfer and usually arrive the same or next business
day. If `recon` has a blocking mismatch for an acquirer, payouts that depend on that acquirer wait.

## Diagnose

1. Check the payout job log for the merchant: `skipped: recon_blocked`, `skipped: negative_balance`, or `sent`.
2. `recon_blocked`: open the `recon` report for the day and follow "Settlement and reconciliation mismatches".
3. `negative_balance`: refunds and chargebacks exceeded the day's captures; the payout resumes when the
   balance is positive. Nothing is broken — explain it to the merchant.
4. `sent`: the transfer left Acme Pay. Give the merchant the transfer reference; anything further is with the banks.

## Mitigate

- Once `recon` is resolved, re-run the payout job for the affected acquirer: `payouts run --date <day> --acquirer <name>`.
  It is idempotent: merchants already paid for that day are skipped.
- If payouts will be more than one business day late, the finance team notifies merchants; tell them early.

## Don't

Don't send manual transfers or release a blocked payout without finance approval.
