package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/store"
)

// Retriever is what search_kb needs.
type Retriever interface {
	Retrieve(ctx context.Context, query string) ([]store.Hit, error)
}

// prop builds one string JSON-schema property (every tool argument is a string).
func prop(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func tool(name, desc string, props map[string]any, required ...string) llm.ToolDef {
	var t llm.ToolDef
	t.Type = "function"
	t.Function.Name, t.Function.Description = name, desc
	t.Function.Parameters = map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
	return t
}

const timeHint = "RFC3339 UTC, e.g. 2026-10-14T02:00:00Z"

// Tools are the read-only tools the model may call (DESIGN §4.5).
var Tools = []llm.ToolDef{
	tool("get_payment", "Get one payment: status, amount, currency, merchant, acquirer, decline code, masked card, 3DS, idempotency key, created_at.",
		map[string]any{"payment_id": prop("Payment id, e.g. pay_7Hq2")}, "payment_id"),
	tool("list_events", "Get a payment's ordered event history (created, authorization, 3DS, declined/captured, webhook attempts).",
		map[string]any{"payment_id": prop("Payment id")}, "payment_id"),
	tool("get_merchant", "Get a merchant's settings: currency, failover on/off, 3DS mode, webhook status, integration (web or SDK version).",
		map[string]any{"merchant_id": prop("Merchant id, e.g. m_017")}, "merchant_id"),
	tool("merchant_status", "Merchant's payments in a time window: approval rate, 3DS abandoned rate, decline-code shares, payments with failing webhooks.",
		map[string]any{"merchant_id": prop("Merchant id"), "from": prop(timeHint), "to": prop(timeHint)}, "merchant_id", "from", "to"),
	tool("provider_status", "Acquirer health in a time window: approval rate, timeout (91) rate, decline-code shares, p50/p95 latency, configured timeout.",
		map[string]any{"acquirer": prop("northbank | bluefin | kestrel"), "from": prop(timeHint), "to": prop(timeHint)}, "acquirer", "from", "to"),
	tool("search_logs", "Search internal service logs (router, gateway, webhook-dispatcher, threeds-service, checkout-telemetry, card-updater, status-poller). All words must match. Max 50 lines.",
		map[string]any{"query": prop("Words to find, may be empty"), "payment_id": prop("Optional payment id"), "merchant_id": prop("Optional merchant id"),
			"service": prop("Optional service name"), "from": prop("Optional, " + timeHint), "to": prop("Optional, " + timeHint)}),
	tool("search_kb", "Search runbooks, postmortems, reference and API docs. Returns numbered sources you can cite as [n].",
		map[string]any{"query": prop("What to look for")}, "query"),
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9_]{3,40}$`)

// args decodes and validates tool arguments (the model's JSON is not trusted).
type args map[string]any

func parseArgs(raw json.RawMessage) (args, error) {
	a := args{}
	if len(raw) == 0 {
		return a, nil
	}
	// Some models send arguments as a JSON string containing JSON.
	var s string
	if json.Unmarshal(raw, &s) == nil {
		raw = json.RawMessage(s)
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("arguments are not a JSON object: %w", err)
	}
	return a, nil
}

func (a args) str(name string, required bool) (string, error) {
	v, ok := a[name]
	if !ok || v == nil || v == "" {
		if required {
			return "", fmt.Errorf("%s is required", name)
		}
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", name)
	}
	return strings.TrimSpace(s), nil
}

func (a args) id(name string, required bool) (string, error) {
	s, err := a.str(name, required)
	if err != nil || s == "" {
		return s, err
	}
	if !idRe.MatchString(s) {
		return "", fmt.Errorf("%s has an invalid format", name)
	}
	return s, nil
}

func (a args) when(name string, required bool) (time.Time, error) {
	s, err := a.str(name, required)
	if err != nil || s == "" {
		return time.Time{}, err
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s must be RFC3339, e.g. 2026-10-14T02:00:00Z", name)
	}
	return t, nil
}

func (a args) window() (time.Time, time.Time, error) {
	from, err := a.when("from", true)
	if err != nil {
		return from, from, err
	}
	to, err := a.when("to", true)
	if err != nil {
		return from, to, err
	}
	if !to.After(from) {
		return from, to, errors.New("to must be after from")
	}
	if to.Sub(from) > 31*24*time.Hour {
		return from, to, errors.New("window longer than 31 days")
	}
	return from, to, nil
}

func asJSON(v any) string {
	b, _ := json.MarshalIndent(v, "", " ")
	return string(b)
}
