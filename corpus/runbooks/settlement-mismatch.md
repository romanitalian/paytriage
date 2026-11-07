---
title: Settlement and reconciliation mismatches
doc_type: runbook
updated: 2026-07-22
owner: payments-oncall
tags: [settlement, reconciliation, recon, ledger, payouts]
---

# Settlement and reconciliation mismatches

## When to use

The daily `recon` job reports a mismatch between an acquirer's settlement file and the `ledger`,
or a merchant reports a payout that does not match their dashboard.

## How it works

Each acquirer sends a settlement file once a day (around 06:00 UTC) listing the captures and refunds it
settled. `recon` matches each line to a ledger entry by acquirer reference, amount and currency.
Unmatched lines on either side are reported. Merchant payouts are calculated from the ledger after `recon`
finishes; a blocking mismatch delays payouts for that acquirer.

## Diagnose

1. Open the `recon` report: which acquirer, how many lines, total amount, and which side is missing.
2. Typical causes:
   | Pattern | Usual cause |
   |---|---|
   | Many lines missing in the ledger, all from one hour | Captures happened during an incident and the ledger write failed after the acquirer accepted |
   | Many lines missing in the acquirer file | Acquirer sent a partial file; a second file usually follows |
   | Small amount differences on FX payments | Currency conversion rounding; within 0.01 per line is tolerated |
   | Whole file missing | Acquirer delivery failure; check the SFTP inbox |
3. For each unmatched capture, look the payment up and check its event history for `payment.captured`.

## Mitigate

1. Partial or missing file: ask the acquirer for a re-send; re-run `recon` afterwards (`recon run --date`).
2. Ledger entries missing: the ledger team replays the capture events; never insert ledger rows by hand.
3. If payouts would be delayed more than one day, tell affected merchants before their payout time.

## Don't

Don't release a blocked payout manually without the finance team's approval.
