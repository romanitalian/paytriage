---
title: Currency and FX issues
doc_type: runbook
updated: 2026-05-08
owner: payments-oncall
tags: [currency, fx, amount, "13", rounding, minor-units]
---

# Currency and FX issues

## Background

Acme Pay accepts EUR, GBP, PLN and SEK. Amounts in the API are integers in **minor units**
(cents, pence, grosze, öre): 24900 means 249.00. Acme Pay does not convert currencies; when a customer's
card is in another currency, the issuer converts and the customer sees the conversion on their statement.

## Symptoms and causes

| Symptom | Cause |
|---|---|
| Declines with code 13 (invalid amount) for one merchant | Merchant sends major units (249 instead of 24900) or decimals |
| Customer charged 100× too much or too little | Same unit mistake, in the other direction — urgent, refunds needed |
| `422 currency_not_enabled` | The merchant's account does not have that currency |
| Customer sees a different amount than the checkout showed | Issuer conversion and fees on a foreign card; not an Acme Pay error |
| Settlement differences of a few cents on SEK or PLN | Acquirer settles in EUR and rounds per line; tolerated within 0.01 per line by `recon` |

## What to do

- Unit mistakes: tell the merchant immediately with three example payments and their amounts. If customers
  were overcharged, the merchant refunds the difference; on-call does not refund.
- Customer statement differences: explain issuer conversion; there is nothing to fix.
