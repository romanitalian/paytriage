---
title: Incident communication and roles
doc_type: runbook
updated: 2026-08-20
owner: payments-oncall
tags: [incident, communication, status-page, severity, roles, postmortem]
---

# Incident communication and roles

## Severity

| Severity | Definition | Response |
|---|---|---|
| SEV1 | Platform approval rate below 50 %, merchants cannot create payments, or duplicate charges at scale | Page the incident commander; status page within 15 min; updates every 30 min |
| SEV2 | One acquirer degraded, or one top-10 merchant badly affected | On-call leads; status page if merchants are affected; updates every hour |
| SEV3 | One merchant affected and a workaround exists | On-call handles; direct message to the merchant |

When unsure between two levels, pick the higher one; lowering it later is free.

## Roles (SEV1 and SEV2)

- **Incident commander**: decides, assigns, keeps the timeline. Does not debug.
- **Operations lead** (usually on-call): investigates and changes things.
- **Communications lead**: status page, merchant messages, internal updates.

For SEV2 one person can hold two roles; for SEV1 the commander must be separate.

## Updates

Every update answers four questions: what is affected, since when (UTC), what we are doing, and when the
next update comes. "Still investigating" is a valid update. Never guess a root cause in a public update.

Template:

> **[SEV2] Elevated declines on PLN payments** — since 02:10 UTC a share of PLN card payments is
> declined because one of our acquirers is responding slowly. We have contacted the acquirer and are
> monitoring. Next update by 03:00 UTC.

## Closing

- Status page: resolved, with the end time.
- Postmortem for every SEV1 and for SEV2 lasting more than 15 minutes, within 5 business days.
  Postmortems are blameless: describe systems and decisions, not people.
