---
title: "PM-2026-10: subscription renewal batch overloaded bluefin's rate limit"
doc_type: postmortem
updated: 2026-10-09
owner: payments-oncall
tags: [bluefin, rate-limit, recurring, subscriptions, "96", sev3]
---

# PM-2026-10: subscription renewal batch overloaded bluefin's rate limit

**Severity**: SEV3 · **Date**: 2026-10-01 · **Duration**: 25 minutes

## Summary

A GBP subscription merchant moved its monthly renewals from a spread-out schedule to a single batch at
00:00 UTC on the 1st. It sent about 600 authorizations per second for several minutes. `bluefin`'s limit
is 400 per second per Acme Pay account, so the excess got `BF-ERR`, stored as 96.

## Impact

- ~11 000 renewals declined with 96 for that merchant; retried successfully the next day by its dunning job.
- Other GBP merchants saw a small rise in 96 during the same minutes.

## Root cause

No per-merchant rate limit below the acquirer's account-wide limit, so one merchant could use it all.

## Action items

- Per-merchant authorization rate limit, default 150 per second (done).
- Ask large subscription merchants to spread renewals over several hours (done).
- Note `bluefin`'s rate limit in "Acquirers — routing, limits and contacts" (done).
