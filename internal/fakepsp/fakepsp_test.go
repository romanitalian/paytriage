package fakepsp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var world = Generate(42)

func TestDeterministic(t *testing.T) {
	other := Generate(42)
	if other.Count() != world.Count() {
		t.Fatalf("counts differ: %d vs %d", other.Count(), world.Count())
	}
	a, _ := world.Payment("pay_7Hq2")
	b, _ := other.Payment("pay_7Hq2")
	if a != b {
		t.Fatalf("anchor payment differs: %+v vs %+v", a, b)
	}
	if world.Count() < 40000 {
		t.Fatalf("only %d payments", world.Count())
	}
}

func TestAnchorPayments(t *testing.T) {
	cases := map[string]struct{ status, code, merchant string }{
		"pay_7Hq2":    {"declined", "91", "m_017"},
		"pay_K3st91b": {"declined", "91", "m_019"},
		"pay_W3bh42":  {"captured", "", "m_042"},
		"pay_D0ub1e":  {"captured", "", "m_008"},
		"pay_D0ub2e":  {"captured", "", "m_008"},
		"pay_3Ds023a": {"abandoned", "", "m_023"},
		"pay_Exp031a": {"declined", "54", "m_031"},
		"pay_Exp036b": {"declined", "54", "m_036"},
		"pay_Nsf051":  {"declined", "51", "m_005"},
	}
	for id, want := range cases {
		p, err := world.Payment(id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if p.Status != want.status || p.DeclineCode != want.code || p.MerchantID != want.merchant {
			t.Errorf("%s = %s/%s/%s, want %+v", id, p.Status, p.DeclineCode, p.MerchantID, want)
		}
	}
	p, _ := world.Payment("pay_7Hq2")
	if p.Currency != "PLN" || p.Acquirer != "kestrel" || p.Amount != 24900 {
		t.Fatalf("pay_7Hq2 = %+v", p)
	}
	if strings.ContainsAny(p.CardMasked[5:], "0123456789") && !strings.Contains(p.CardMasked, "••••") {
		t.Fatalf("card not masked: %q", p.CardMasked)
	}
}

func TestScenario1KestrelTimeouts(t *testing.T) {
	in, _ := world.ProviderStatus("kestrel", time.Date(2026, 10, 14, 2, 10, 0, 0, time.UTC), time.Date(2026, 10, 14, 2, 40, 0, 0, time.UTC))
	normal, _ := world.ProviderStatus("kestrel", time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC))
	if in.TimeoutRate < 0.3 || in.TimeoutRate > 0.46 || normal.TimeoutRate > 0.02 {
		t.Fatalf("timeout rate in window %.3f, normal %.3f", in.TimeoutRate, normal.TimeoutRate)
	}
	if in.P95LatencyMS < 19000 || normal.P95LatencyMS > 5000 {
		t.Fatalf("p95 in window %d, normal %d", in.P95LatencyMS, normal.P95LatencyMS)
	}
	nb, _ := world.ProviderStatus("northbank", time.Date(2026, 10, 14, 2, 10, 0, 0, time.UTC), time.Date(2026, 10, 14, 2, 40, 0, 0, time.UTC))
	if nb.TimeoutRate > 0.05 {
		t.Fatalf("northbank should be healthy, timeout rate %.3f", nb.TimeoutRate)
	}
	m, _ := world.Merchant("m_017")
	if m.Failover {
		t.Fatal("m_017 must have failover off")
	}
}

func TestScenario2Webhooks(t *testing.T) {
	ev, _ := world.Events("pay_W3bh42")
	failed := 0
	for _, e := range ev {
		if e.Type == "webhook.attempt" && e.Fields["http_status"] == "502" {
			failed++
		}
		if e.Type == "webhook.delivered" {
			t.Fatal("webhook should not be delivered")
		}
	}
	if failed < 5 {
		t.Fatalf("only %d failed attempts", failed)
	}
	if len(world.SearchLogs(LogQuery{Query: "in-flight=20/20", Merchant: "m_042"})) == 0 {
		t.Fatal("no concurrency log")
	}
}

func TestScenario3DoubleCharge(t *testing.T) {
	a, _ := world.Payment("pay_D0ub1e")
	b, _ := world.Payment("pay_D0ub2e")
	if a.CardFingerprint != b.CardFingerprint || a.OrderRef != b.OrderRef || a.Amount != b.Amount {
		t.Fatal("pair does not match")
	}
	if a.IdempotencyKey != "" || b.IdempotencyKey != "" {
		t.Fatal("pair must have no idempotency key")
	}
	if d := b.CreatedAt.Sub(a.CreatedAt); d != 4*time.Second {
		t.Fatalf("gap %v", d)
	}
	logs := world.SearchLogs(LogQuery{PaymentID: "pay_D0ub2e", Query: "card_number"})
	if len(logs) != 1 || !strings.Contains(logs[0].Message, "4111111111111111") {
		t.Fatal("the planted card number line is missing (needed for redaction tests)")
	}
}

func TestScenario4ThreeDS(t *testing.T) {
	in, _ := world.MerchantStatus("m_023", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC))
	before, _ := world.MerchantStatus("m_023", time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if in.AbandonedRate < 0.25 || before.AbandonedRate > 0.1 {
		t.Fatalf("abandoned rate in %.3f before %.3f", in.AbandonedRate, before.AbandonedRate)
	}
	if len(world.SearchLogs(LogQuery{Query: "csp frame-src", Merchant: "m_023"})) == 0 {
		t.Fatal("no CSP violation logs")
	}
}

func TestScenario5CardUpdater(t *testing.T) {
	errs := world.SearchLogs(LogQuery{Service: "card-updater", Query: "401"})
	if len(errs) != 3 {
		t.Fatalf("want 3 nights of 401, got %d", len(errs))
	}
	st, _ := world.MerchantStatus("m_031", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	if st.DeclineCodes["54"] < 0.15 {
		t.Fatalf("54 share %.3f", st.DeclineCodes["54"])
	}
}

func TestScenariosGroundTruth(t *testing.T) {
	if len(world.Scenarios()) != 5 {
		t.Fatalf("%d scenarios", len(world.Scenarios()))
	}
}

func TestSearchLogsLimit(t *testing.T) {
	if n := len(world.SearchLogs(LogQuery{Query: "delivery", Limit: 500})); n != 50 {
		t.Fatalf("limit not enforced: %d", n)
	}
}

func TestHTTP(t *testing.T) {
	srv := httptest.NewServer(Handler(world))
	defer srv.Close()
	for path, want := range map[string]int{
		"/payments/pay_7Hq2":        200,
		"/payments/pay_7Hq2/events": 200,
		"/merchants/m_017":          200,
		"/providers/kestrel/status?from=2026-10-14T02:10:00Z&to=2026-10-14T02:40:00Z": 200,
		"/logs?q=timeout&payment_id=pay_7Hq2":                                         200,
		"/payments/pay_nope":                                                          404,
		"/providers/kestrel/status?from=yesterday":                                    400,
	} {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s = %d, want %d", path, resp.StatusCode, want)
		}
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/payments/pay_7Hq2", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %d, want 405 (read-only)", resp.StatusCode)
	}
}
