---
title: "PM-2026-05: 3DS directory server outage at Lumen3DS, challenges failed for all merchants"
doc_type: postmortem
updated: 2026-05-19
owner: payments-oncall
tags: [3ds, lumen3ds, directory-server, ds_timeout, abandoned, sev1]
---

# PM-2026-05: 3DS directory server outage at Lumen3DS, challenges failed for all merchants

**Severity**: SEV1 · **Date**: 2026-05-14 · **Duration**: 1 hour 10 minutes

## Summary

Our then 3DS server provider, Lumen3DS, lost its connection to one card scheme's directory server. Every
3DS flow for that scheme failed with `ds_timeout` in `threeds-service`. Payments needing authentication
ended as `abandoned`; frictionless payments for the other scheme were fine.

## Impact

- About 40 % of payments that required 3DS were abandoned during the window, across all merchants.
- No authorization was attempted for those payments, so nobody was charged.

## How this differed from merchant-side 3DS problems

The failure hit **every** merchant at the same moment, and `threeds-service` logged `ds_timeout`.
Merchant-side problems (for example a Content-Security-Policy that blocks the challenge iframe) affect one
merchant and leave no error on our side: the challenge simply times out after 10 minutes.

## Timeline (UTC)

- 16:20 `ds_timeout` errors start; abandoned rate rises.
- 16:28 Alert; SEV1 declared 16:33.
- 16:45 Lumen3DS confirms the outage on its status page.
- 17:30 Connection restored; rates normal by 17:35.

## Action items

- Alert on `ds_timeout` and `acs_unreachable` rates per scheme (done).
- Evaluate a second 3DS provider (led to the move to Arcway in October 2026).
- Runbook section "Provider side" in "3-D Secure challenge timeouts" (done).
