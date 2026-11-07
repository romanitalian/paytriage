---
title: "PM-2025-06: northbank client certificate expired, all EUR payments failed with 96"
doc_type: postmortem
updated: 2025-06-09
owner: payments-oncall
tags: [northbank, certificate, tls, "96", eur, sev1]
---

# PM-2025-06: northbank client certificate expired, all EUR payments failed with 96

**Severity**: SEV1 · **Date**: 2025-06-04 · **Duration**: 38 minutes (08:00–08:38 UTC)

## Summary

The client certificate Acme Pay uses for mutual TLS with `northbank` expired at 08:00 UTC. Every
authorization to `northbank` failed during the TLS handshake and was recorded as code 96. EUR payments
without failover enabled failed outright.

## Impact

- ~9 400 EUR payments failed with 96 over 38 minutes (approval rate for EUR fell to 18 %).
- Merchants with failover on were routed to `bluefin` and mostly unaffected.

## Timeline (UTC)

- 08:00 Certificate expires; 96 rate on `northbank` jumps to 100 %.
- 08:03 Alerts fire; SEV1 declared at 08:06.
- 08:12 Router logs show `tls: certificate expired`.
- 08:15 Incident commander approves draining `northbank` (`acquirer.mode = drain`); EUR moves to `bluefin`.
- 08:31 New certificate deployed; `northbank` set back to `active` at 08:38.

## Root cause

The certificate renewal depended on a calendar reminder for one person who was on leave. No monitoring
checked certificate expiry dates.

## Action items

- Monitor expiry of every acquirer and 3DS client certificate; alert 30 and 7 days ahead (done).
- Renewal owned by the platform team rotation, not a person (done).
- Add the "Acquirer failover and drain" runbook (done).
