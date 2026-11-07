package fakepsp

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// Handler serves the read-only API: GET only, anything else is 405.
//
//	GET /payments/{id}
//	GET /payments/{id}/events
//	GET /merchants/{id}
//	GET /merchants/{id}/status?from=RFC3339&to=RFC3339
//	GET /providers/{acquirer}/status?from=RFC3339&to=RFC3339
//	GET /logs?q=&payment_id=&merchant_id=&service=&from=&to=
func Handler(p *PSP) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /payments/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := p.Payment(r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("GET /payments/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		v, err := p.Events(r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("GET /merchants/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := p.Merchant(r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("GET /merchants/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		from, to, err := window(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		v, err := p.MerchantStatus(r.PathValue("id"), from, to)
		reply(w, v, err)
	})
	mux.HandleFunc("GET /providers/{acquirer}/status", func(w http.ResponseWriter, r *http.Request) {
		from, to, err := window(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		v, err := p.ProviderStatus(r.PathValue("acquirer"), from, to)
		reply(w, v, err)
	})
	mux.HandleFunc("GET /logs", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		from, to, err := optionalWindow(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reply(w, p.SearchLogs(LogQuery{Query: q.Get("q"), PaymentID: q.Get("payment_id"), Merchant: q.Get("merchant_id"),
			Service: q.Get("service"), From: from, To: to}), nil)
	})
	return readOnly(mux)
}

func readOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read-only", http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any, err error) {
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func window(r *http.Request) (time.Time, time.Time, error) {
	from, err := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
	if err != nil {
		return time.Time{}, time.Time{}, errors.New("from: RFC3339 time required")
	}
	to, err := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
	if err != nil {
		return time.Time{}, time.Time{}, errors.New("to: RFC3339 time required")
	}
	return from, to, nil
}

func optionalWindow(r *http.Request) (time.Time, time.Time, error) {
	var from, to time.Time
	var err error
	if s := r.URL.Query().Get("from"); s != "" {
		if from, err = time.Parse(time.RFC3339, s); err != nil {
			return from, to, errors.New("from: RFC3339 time")
		}
	}
	if s := r.URL.Query().Get("to"); s != "" {
		if to, err = time.Parse(time.RFC3339, s); err != nil {
			return from, to, errors.New("to: RFC3339 time")
		}
	}
	return from, to, nil
}
