---
title: Acquirer timeouts and code 91 spikes
doc_type: runbook
updated: 2026-09-18
owner: payments-oncall
tags: [acquirer, timeout, "91", "96", failover, router]
---

# Acquirer timeouts and code 91 spikes

## When to use

- Alert `acquirer_timeout_rate_high` fired, or
- Response code 91 (or 96) rises above 2 % for one acquirer for 5 minutes, or
- Merchants report "payments hang then fail".

## Severity

- One acquirer degraded: **SEV2**.
- Two or more acquirers, or platform approval rate below 50 %: **SEV1** — page the incident commander.

## Diagnose

1. Open the provider status board (`provider_status`) for the last 60 minutes. Compare
   `timeout_rate` and `p95_latency_ms` for `northbank`, `bluefin` and `kestrel`.
   - Only one acquirer is up → the acquirer is the problem. Continue.
   - All acquirers are up → suspect our side (router, network egress). Go to "Our side" below.
2. Check the acquirer's maintenance calendar. `kestrel` has a weekly window on Tuesday 02:00–03:00 UTC
   and its maintenance has overrun before.
3. Compare p95 latency with our timeout for that acquirer (`northbank` 25 s, `kestrel` 20 s, `bluefin` 25 s).
   If p95 sits just above the timeout, we are cutting off answers that would have arrived.
4. Look at which merchants are affected. Merchants whose currency routes only to that acquirer
   (for example PLN on `kestrel`) are hit hardest.

## Mitigate

1. **Enable failover** for affected merchants: admin console → merchant → Routing → `router.failover = on`.
   Failover retries timeouts and 91/96 on the secondary acquirer. It never retries issuer declines.
   Check that the secondary acquirer supports the merchant's currency first.
2. If the whole acquirer is down, set it to `drain` in the router so new payments skip it.
3. Do **not** raise the timeout above 30 s: merchants' own HTTP clients time out at 30–60 s and will
   retry, which risks duplicate payments if they do not send an `Idempotency-Key`.
4. Contact the acquirer's support desk with the time window, the error rate and five example payment ids.

## Our side

If every acquirer shows timeouts at once:

- Check `router` pod restarts and CPU throttling.
- Check egress NAT / proxy saturation (connection errors in `router` logs: `dial tcp: i/o timeout`).
- Roll back the last `router` deploy if it happened in the last hour.

## After the incident

- Turn failover back off unless the merchant asked to keep it (it adds latency on declines).
- Declined payments are not retried automatically; tell affected merchants which payments failed with 91
  so they can ask customers to retry.
- Write a postmortem if the impact lasted more than 15 minutes.
