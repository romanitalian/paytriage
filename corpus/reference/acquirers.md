---
title: Acquirers — routing, limits and contacts
doc_type: reference
updated: 2026-10-08
owner: payments-oncall
tags: [acquirer, northbank, bluefin, kestrel, routing, timeout, maintenance]
---

# Acquirers — routing, limits and contacts

Acme Pay sends card authorizations to three acquirers. The `router` picks one per payment by currency
and merchant configuration, and maps the acquirer's answer to an ISO 8583 response code.

## Overview

| Acquirer | Share of volume | Primary for | Secondary for | Auth timeout | Raw codes |
|---|---|---|---|---|---|
| `northbank` | ~50 % | EUR | GBP | 25 s | ISO 8583 |
| `bluefin` | ~30 % | GBP, SEK | EUR | 25 s | own strings (`BF-…`), mapped by the router |
| `kestrel` | ~20 % | PLN | EUR | 20 s | ISO 8583 |

PLN payments have no secondary acquirer: when `kestrel` is degraded, PLN merchants cannot fail over.

## northbank

- Most stable of the three; incidents are rare and usually certificate or network related.
- Uses mutual TLS. Our client certificate is renewed by the platform team every 12 months;
  an expired certificate shows up as code 96 on every EUR payment at once.
- Settlement file arrives around 05:30 UTC.

## bluefin

- Returns its own result strings; the router maps them (see "Card authorization response codes").
  An unknown string is stored as 96 and logged as `unmapped_raw_code`.
- Rate limit: 400 authorizations per second per Acme Pay account. Above that it answers `BF-ERR`.
- Settlement file arrives around 06:15 UTC, sometimes in two parts.

## kestrel

- Weekly maintenance window: **Tuesday 02:00–03:00 UTC**. During the window latency rises; the window
  has overrun before, and p95 latency above our 20-second timeout turns into code 91 declines.
- Announces maintenance on its partner portal 48 hours ahead; on-call should check the portal
  every Monday.
- Settlement file arrives around 06:45 UTC.

## Router settings that on-call may change

| Setting | Where | Effect |
|---|---|---|
| `router.failover = on` | admin console → merchant → Routing | Retry timeouts and 91/96 on the merchant's secondary acquirer |
| `acquirer.mode = drain` | admin console → Acquirers | New payments skip the acquirer; in-flight ones finish |
| `acquirer.mode = active` | admin console → Acquirers | Back to normal routing |

Timeouts are changed only by the router team, through a config change with review.

## Contacts

Each acquirer has a 24/7 support desk reachable through its partner portal. When opening a case, give:
the time window in UTC, the error or timeout rate, the affected currencies, and five example payment ids
with their acquirer references.
