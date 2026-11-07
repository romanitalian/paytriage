# Acme Pay — world bible

Single source of truth for the synthetic world. The corpus (`corpus/`), the fake PSP
(`internal/fakepsp`) and the golden set (`eval/golden.yaml`) are all written from this file,
so they agree with each other. **This file is not ingested** — it holds the scenario ground truth
the evals check against. Everything here is fictional; only ISO 8583 response codes and HTTP
semantics are real public standards.

Write golden questions from this file, not from corpus chunks, so the eval doesn't overfit the wording.

## Company

**Acme Pay** is a mid-size payment service provider (PSP) for online merchants in Europe.
Card payments only (Visa, Mastercard), EUR / GBP / PLN / SEK. ~50 merchants, ~100k payments a day.

## Acquirers

| Acquirer | Share | Raw codes | Notes |
|---|---|---|---|
| `northbank` | 50% | ISO 8583 two-character codes | Primary for EUR. Stable. Timeout 25 s. |
| `bluefin` | 30% | Own strings, mapped to ISO by the router (`BF-DECLINE` → 05, `BF-NSF` → 51, `BF-LIMIT` → 61 (added after PM-2025-11), `BF-EXPIRED` → 54, `BF-TIMEOUT` → 91, `BF-ERR` → 96) | Primary for GBP / SEK. |
| `kestrel` | 20% | ISO 8583 | Primary for PLN, secondary for EUR. Known for latency spikes during its maintenance windows (Tue 02:00–03:00 UTC). Timeout 20 s. |

Routing: the `router` picks the acquirer by currency and merchant config. Failover (secondary acquirer)
is per merchant, off by default, enabled by on-call through the admin console (`router.failover = on`).
Failover only applies to timeouts and code 91/96, never to issuer declines.

## Internal services

| Service | Role |
|---|---|
| `gateway` | Merchant-facing API (`api.acmepay.example`), auth by API key, idempotency |
| `router` | Chooses the acquirer, maps raw codes to ISO, applies failover |
| `threeds-service` | 3-D Secure 2 flows; talks to the 3DS server provider |
| `webhook-dispatcher` | Delivers events to merchant endpoints with retries |
| `ledger` | Double-entry ledger; captures, refunds, settlement files |
| `card-updater` | Nightly job that refreshes stored cards via the schemes' account updater |
| `recon` | Daily reconciliation of acquirer settlement files against the ledger |

3DS server provider: **Lumen3DS** until 2026-09-30, **Arcway** from 2026-10-01.
Status page for providers: `status.acmepay.example` (internal); `provider_status` tool reads the same data.

## Identifiers

- Payments: `pay_` + 4–12 base62 chars (`pay_7Hq2`). Refunds: `rf_…`. Merchants: `m_001` … `m_050`.
- Events, in order: `payment.created`, `payment.authorization_requested`, `threeds.challenge_started`,
  `threeds.completed` / `threeds.timeout`, `payment.authorized` / `payment.declined`, `payment.captured`,
  `payment.refunded`, `webhook.attempt`, `webhook.delivered` / `webhook.failed`.
- Idempotency: `Idempotency-Key` header on `POST /v1/payments` and `POST /v1/refunds`; keys live 24 h;
  same key + same body → original response replayed; same key + different body → `409 idempotency_conflict`.

## Policies that the corpus states

- Webhook retries: attempts at 0, 30 s, 2 m, 10 m, 30 m, 1 h, 2 h, 4 h, 8 h, 16 h (10 attempts, ~31 h).
  An endpoint with 100 % failures for 24 h is auto-paused; merchant gets an email.
  Dispatcher concurrency per merchant: 20 in-flight deliveries.
- 3DS challenge timeout: 10 minutes; after that the payment is `abandoned` (no authorization attempt).
- Authorization holds: captured within 7 days, otherwise released.
- Refunds: only for captured payments, up to the captured amount, within 180 days.
- Decline-rate alert: approval rate for a merchant or acquirer drops > 10 points below its 7-day baseline for 10 min.
- Severity: SEV1 = approvals < 50 % platform-wide or duplicate charges at scale; SEV2 = one acquirer or
  one large merchant degraded; SEV3 = single merchant, workaround exists.

## Incident scenarios (ground truth — not in the corpus)

| # | Scenario | Window | Root cause | Signals |
|---|---|---|---|---|
| 1 | Acquirer timeout spike | 2026-10-14 02:10–02:40 UTC | `kestrel` maintenance overran; auth p95 latency 21 s > 20 s timeout | code 91 on `kestrel` jumps from 0.3 % to 38 %; PLN merchants hit hardest; failover off for m_017 |
| 2 | Webhook retry storm | 2026-10-20 09:00–13:30 UTC | m_042 deployed a broken endpoint returning 502; retries pile up and saturate its 20-slot concurrency | `webhook.failed` with 502 for m_042; queue depth grows; other merchants unaffected |
| 3 | Double charge | 2026-10-22 16:05 UTC | m_008's mobile client retried `POST /v1/payments` after a client-side timeout **without** `Idempotency-Key` → two payments, both captured | two payments, same card fingerprint / amount / order ref, 4 s apart: `pay_D0ub1e` and `pay_D0ub2e` |
| 4 | 3DS timeouts after provider change | 2026-10-01 → 2026-10-03 | Arcway challenge page blocked by m_023's Content-Security-Policy (`frame-src` lacked the Arcway domain) → challenges never render → 10-min timeout | `threeds.timeout` share for m_023 rises from 2 % to 31 %; payments `abandoned`; other merchants normal |
| 5 | Expired-card batch | 2026-11-01 | `card-updater` nightly job failed silently for 3 nights (expired upstream credential) → subscription renewals on 1 Nov charged stale cards | spike of code 54 on recurring payments of m_031 and m_036; `card-updater` last success 2026-10-29 |

Payment `pay_7Hq2` (used in DESIGN examples) belongs to scenario 1: m_017, PLN 249.00, `kestrel`, declined 91 at 02:21 UTC.

## Corpus

| Folder | v0 (M0) | v1 (M1, done) |
|---|---|---|
| `corpus/runbooks/` | 10 | 25 |
| `corpus/reference/` | response codes | + acquirers, event catalog |
| `corpus/postmortems/` | — | 13, incl. older look-alikes of scenarios 1–3 (PM-2025-03 kestrel timeouts, PM-2025-09 webhook retry storm, PM-2025-08 double charges) and a provider-side contrast to scenario 4 (PM-2026-05) |
| `corpus/api/` | — | payments, refunds, webhooks, errors |

Front matter on every corpus file: `title`, `doc_type`, `updated`, `owner`, `tags`.
