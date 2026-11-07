---
title: Card authorization response codes
doc_type: reference
updated: 2026-10-12
owner: payments-oncall
tags: [iso8583, decline, response-code]
---

# Card authorization response codes

Acme Pay normalizes every acquirer answer to an ISO 8583 two-character response code before it is
stored on the payment and sent to merchants (`decline_code` field). `bluefin` returns its own strings;
the router maps them (see the mapping table at the end).

## How to read a decline

- **Issuer declines** come from the cardholder's bank. Acme Pay cannot fix them; the merchant or
  the cardholder must act. Retrying the same card immediately rarely helps and can trigger fraud rules.
- **System declines** (91, 96) mean the issuer or a network hop did not answer. These are ours to
  investigate: check the acquirer first.
- **Soft vs hard**: a soft decline may succeed later or with step-up authentication; a hard decline
  will not succeed with the same card.

## Codes

| Code | Meaning | Type | Retry? | What to tell the merchant |
|---|---|---|---|---|
| 00 | Approved | — | — | — |
| 05 | Do not honor | Issuer, soft | Not immediately; at most once after 24 h | The bank declined without a reason. Ask the customer to contact their bank or use another card. |
| 12 | Invalid transaction | Issuer, hard | No | The card cannot be used for this kind of payment (e.g. card-not-present blocked). |
| 13 | Invalid amount | Hard | No | Check the amount and currency the merchant sent. Often a formatting bug on the merchant side. |
| 14 | Invalid card number | Hard | No | The number fails issuer validation. Ask the customer to re-enter the card. |
| 30 | Format error | System | No | Malformed request reached the acquirer. Usually an Acme Pay or acquirer integration bug — escalate. |
| 41 | Lost card | Issuer, hard | Never | Do not retry. Do not tell the customer the card was reported lost; say "declined by bank". |
| 43 | Stolen card | Issuer, hard | Never | Same as 41. |
| 51 | Insufficient funds | Issuer, soft | Yes, later (subscriptions: retry schedule) | The customer lacks funds or credit. They can top up or use another card. |
| 54 | Expired card | Issuer, hard | No, until the card is updated | The card on file has expired. For subscriptions, check whether the card updater refreshed it. |
| 55 | Incorrect PIN | Issuer | No | Rare for online payments; indicates a terminal-style flow. |
| 57 | Transaction not permitted to cardholder | Issuer, hard | No | The card type does not allow this purchase (e.g. gambling, foreign currency). |
| 59 | Suspected fraud | Issuer | No | The bank's fraud system blocked it. Customer must contact the bank. |
| 61 | Exceeds amount limit | Issuer, soft | Later or smaller amount | Customer's daily or per-transaction limit hit. |
| 62 | Restricted card | Issuer, hard | No | The card is restricted by region or type. |
| 65 | Exceeds frequency limit | Issuer, soft | Later, or with 3DS | Too many attempts. In the EU this often means strong customer authentication is required — retry with a 3DS challenge. |
| 91 | Issuer or switch inoperative | System, soft | Yes, with failover | The issuer or acquirer did not answer in time. Check the acquirer's timeout rate first; see runbook "Acquirer timeouts". |
| 96 | System malfunction | System, soft | Yes, with failover | Error inside the acquirer or network. Treat like 91. |

## Patterns worth knowing

- A spike of **91** on one acquirer and not the others is almost always the acquirer, not issuers.
- A spike of **54** concentrated on recurring payments points at stored-card freshness (card updater),
  not at the issuers.
- A spike of **05** on one merchant only, with normal rates elsewhere, often follows a change in that
  merchant's traffic (new country, new product, bot traffic). Check fraud signals before escalating to the acquirer.
- **51** rises naturally at the end of the month; compare with the same day last month before paging.

## `bluefin` code mapping

| `bluefin` raw | ISO |
|---|---|
| `BF-OK` | 00 |
| `BF-DECLINE` | 05 |
| `BF-NSF` | 51 |
| `BF-LIMIT` | 61 |
| `BF-EXPIRED` | 54 |
| `BF-FRAUD` | 59 |
| `BF-TIMEOUT` | 91 |
| `BF-ERR` | 96 |

An unknown `bluefin` string is stored as 96 and logged by the router as `unmapped_raw_code`.
New unmapped codes should be added to the mapping table; open a ticket for the router team.
