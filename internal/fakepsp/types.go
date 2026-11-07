// Package fakepsp is a synthetic Acme Pay: payments, event histories, merchant settings, provider
// statistics and service logs, generated deterministically from a seed, with the five incident
// scenarios from docs/WORLD.md injected at known times with known root causes.
//
// It is read-only by construction: there is no method that changes state after Generate.
// The agent's tools call it in-process; the HTTP handler exposes the same reads.
package fakepsp

import "time"

// Payment is one card payment as Acme Pay stores it. Card data is masked; there is no PAN here.
type Payment struct {
	ID              string    `json:"id"`
	MerchantID      string    `json:"merchant_id"`
	Amount          int64     `json:"amount"` // minor units
	Currency        string    `json:"currency"`
	Acquirer        string    `json:"acquirer"`
	Status          string    `json:"status"` // authorized | captured | declined | abandoned | refunded
	DeclineCode     string    `json:"decline_code,omitempty"`
	RawCode         string    `json:"raw_code,omitempty"`
	CardMasked      string    `json:"card"`
	CardFingerprint string    `json:"card_fingerprint"`
	ThreeDS         string    `json:"threeds"` // none | frictionless | challenge
	Recurring       bool      `json:"recurring"`
	OrderRef        string    `json:"order_ref"`
	IdempotencyKey  string    `json:"idempotency_key,omitempty"`
	AuthLatencyMS   int       `json:"auth_latency_ms,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// Event is one entry in a payment's history.
type Event struct {
	PaymentID string            `json:"payment_id"`
	Type      string            `json:"type"`
	At        time.Time         `json:"at"`
	Fields    map[string]string `json:"fields,omitempty"`
}

// LogLine is one structured log line from an internal service.
type LogLine struct {
	At        time.Time `json:"at"`
	Service   string    `json:"service"`
	Level     string    `json:"level"`
	PaymentID string    `json:"payment_id,omitempty"`
	Merchant  string    `json:"merchant_id,omitempty"`
	Message   string    `json:"message"`
}

// Merchant is a merchant's configuration as on-call sees it in the admin console.
type Merchant struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Currency      string `json:"currency"`
	Failover      bool   `json:"failover"`
	ThreeDS       string `json:"threeds"` // risk_based | always | never
	WebhookStatus string `json:"webhook_status"`
	Subscriptions bool   `json:"subscriptions"`
	Integration   string `json:"integration"` // e.g. "web", "ios-sdk 2.4.1"
}

// ProviderStatus summarizes one acquirer over a time window.
type ProviderStatus struct {
	Acquirer     string             `json:"acquirer"`
	From         time.Time          `json:"from"`
	To           time.Time          `json:"to"`
	Payments     int                `json:"payments"`
	ApprovalRate float64            `json:"approval_rate"`
	TimeoutRate  float64            `json:"timeout_rate"` // share declined with 91
	DeclineCodes map[string]float64 `json:"decline_codes"`
	P50LatencyMS int                `json:"p50_latency_ms"`
	P95LatencyMS int                `json:"p95_latency_ms"`
	TimeoutMS    int                `json:"timeout_ms"`
}

// Scenario is the ground truth for one injected incident. Used by the eval, never shown to the agent.
type Scenario struct {
	ID        int
	Name      string
	From, To  time.Time
	RootCause string
}
