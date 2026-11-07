---
title: Recurring payments and retry rules
doc_type: runbook
updated: 2026-07-15
owner: payments-oncall
tags: [recurring, subscriptions, dunning, retries, "51", "05", "54"]
---

# Recurring payments and retry rules

Subscription merchants charge stored cards without the customer present (merchant-initiated
transactions). Card scheme rules limit how often a declined payment may be retried.

## Retry rules by decline code

| Code | Retry allowed? | Schedule |
|---|---|---|
| 51 insufficient funds | Yes | Up to 4 retries over 14 days, e.g. day 1, 3, 7, 14 |
| 05 do not honor | Yes, carefully | Up to 2 retries, at least 24 hours apart |
| 61 / 65 limit exceeded | Yes | After 24 hours |
| 91 / 96 system | Yes | After the incident; once |
| 54 expired card | No | Only after the card is updated |
| 14, 41, 43, 57, 59, 62 | Never | Ask the customer for a new card |

Retrying a "never" code counts against the merchant with the schemes and can lead to fines.

## On-call relevance

- After an acquirer incident (91/96), merchants ask whether to retry failed renewals. Yes, once, after the
  incident is resolved — tell them the resolution time.
- A spike of 54 on renewals is almost always the card updater, not issuers (see "card-updater job operations").
- Acme Pay does not retry recurring payments automatically; merchants run their own dunning.
