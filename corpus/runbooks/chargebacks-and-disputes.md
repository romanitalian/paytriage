---
title: Chargebacks and disputes
doc_type: runbook
updated: 2026-07-03
owner: payments-oncall
tags: [chargeback, dispute, evidence, fraud, merchant]
---

# Chargebacks and disputes

A chargeback is a cardholder's bank reversing a captured payment. It arrives from the acquirer as a
dispute on the payment, days or weeks after the purchase. Chargebacks are handled by the risk team during
business hours; on-call is involved only when something looks systemic.

## When on-call should act

- A merchant receives far more disputes than usual in one day (more than 3× its 30-day average).
- Disputes arrive for payments that Acme Pay never captured — that points at a data problem.
- Many disputes share a reason code that suggests duplicate processing ("duplicate", "paid by other means").

## Diagnose

1. Group the new disputes by reason: fraud, duplicate, product not received, credit not processed.
2. **Fraud reasons on one merchant**: check for a recent card-testing attack on that merchant — tested
   cards that were approved often come back as fraud chargebacks 1–3 weeks later.
3. **Duplicate reasons**: look for pairs of captured payments with the same card, amount and order
   reference. See "Customer charged twice".
4. **Credit not processed**: check the refunds for those payments; a stuck refund submitter causes these.

## Mitigate

- Systemic duplicates or stuck refunds: fix the cause (see the matching runbooks) and tell the risk team
  which disputes are covered, so they can respond with evidence in bulk.
- Fraud wave: put the merchant on the strict velocity profile and forced 3DS (see "Fraud and bot traffic").

## Don't

- Don't refund a payment that already has an open dispute: the customer would be paid twice.
- Don't contact cardholders; all communication goes through the merchant.
