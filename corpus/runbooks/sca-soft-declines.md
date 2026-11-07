---
title: Strong customer authentication soft declines (code 65)
doc_type: runbook
updated: 2026-06-25
owner: payments-oncall
tags: [sca, 3ds, "65", soft-decline, psd2, europe]
---

# Strong customer authentication soft declines (code 65)

## Background

In the European Economic Area and the UK, issuers may decline an online payment that was not
authenticated with 3-D Secure. The most common answer is code **65** ("exceeds frequency limit"),
which in this context means "retry with authentication". It is a soft decline: the same card usually
succeeds after a 3DS challenge.

## When to use

The share of 65 declines for a merchant rises above 3 %, or a merchant reports "declined, then
approved on the second try".

## Diagnose

1. Check the merchant's 3DS mode (admin console → Risk → `threeds`):
   - `never` — someone disabled 3DS, often to "fix" a 3DS problem. That turns challenges into 65 declines.
   - `risk_based` — normal. Check whether the issuers involved recently tightened their rules (one BIN range or country).
2. Check whether Acme Pay retries 65 with 3DS automatically for this merchant (`sca_retry = on`).
   It is on by default; merchants with their own checkout flow sometimes turn it off.
3. Look at an example payment: a `payment.declined` with code 65 followed by a new payment with a
   `threeds.challenge_started` means the merchant retried correctly.

## Mitigate

- Turn 3DS back to `risk_based` and `sca_retry = on` unless the merchant has a documented reason.
- If 3DS was disabled because challenges were failing, fix that cause instead (see "3-D Secure challenge timeouts").

## Don't

Don't retry 65 declines without authentication; the issuer will decline again.
