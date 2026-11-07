---
title: "PM-2026-08: egress IP change broke merchant webhook allowlists"
doc_type: postmortem
updated: 2026-08-25
owner: payments-oncall
tags: [webhook, egress, ip-allowlist, "403", network, sev2]
---

# PM-2026-08: egress IP change broke merchant webhook allowlists

**Severity**: SEV2 · **Date**: 2026-08-19 · **Duration**: about 26 hours for the last merchant

## Summary

A network migration gave the `webhook-dispatcher` new outbound IP addresses. The change was announced
to merchants only 24 hours before. Merchants that allowlist our addresses rejected deliveries with 403.

## Impact

- 31 merchants received no webhooks for between 2 and 26 hours; deliveries were retried and arrived after
  the merchants updated their allowlists.
- Three merchants' endpoints were auto-paused after 24 hours of failures and had to be resumed manually.

## Detection

Webhook failure alerts for many merchants at once, all with 403, starting at the migration time.

## Root cause

The change process did not treat outbound IPs as part of the public contract with merchants.

## Action items

- Outbound IP changes require 30 days' notice and a period where both old and new addresses are used (done).
- The published IP list is versioned and has a machine-readable endpoint (done).
- "Webhook delivery failures" runbook: "Our side — a change in outbound IPs breaks every allowlist" (done).
