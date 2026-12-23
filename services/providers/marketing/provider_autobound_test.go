package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const autoboundTestCredentials = `{"apiKey":"secret"}`

func newAutoboundTestExecutor(t *testing.T, handler http.HandlerFunc) *autoboundExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &autoboundExecutor{client: server.Client(), baseURL: server.URL}
}

func TestAutoboundGetAccount(t *testing.T) {
	t.Parallel()

	executor := newAutoboundTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/account" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "secret" {
			t.Fatalf("x-api-key = %q", got)
		}
		_, _ = io.WriteString(w, `{"customer_id":"c1","customer_name":"Acme","rate_limit":60,"credit_balance":5}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autobound.get_account",
		Credentials: autoboundTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	account := out.(map[string]any)["account"].(map[string]any)
	if account["customerId"] != "c1" || account["creditBalance"] != 5 || account["rateLimit"] != 60 {
		t.Fatalf("account = %#v", account)
	}
	if _, ok := account["raw"]; !ok {
		t.Fatalf("raw missing: %#v", account)
	}
}

func TestAutoboundListSignalTypes(t *testing.T) {
	t.Parallel()

	executor := newAutoboundTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/signals/types" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("include_counts") != "true" || query.Get("association") != "company" || query.Get("since") != "2026-01-01T00:00:00Z" {
			t.Fatalf("query = %#v", query)
		}
		_, _ = io.WriteString(w, `{"signal_types":[{"type":"hiring","association":"company","count":3,"refresh_cadence":"daily","refresh_hours":24},"funding"],"total_signals":9,"counted_at":"2026-01-02T00:00:00Z"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autobound.list_signal_types",
		Credentials: autoboundTestCredentials,
		Input:       map[string]any{"includeCounts": true, "association": "company", "since": "2026-01-01T00:00:00Z"},
	})
	if err != nil {
		t.Fatalf("list_signal_types: %v", err)
	}
	result := out.(map[string]any)
	types := result["signalTypes"].([]any)
	if len(types) != 2 {
		t.Fatalf("signalTypes = %#v", types)
	}
	first := types[0].(map[string]any)
	if first["type"] != "hiring" || first["count"] != 3 || first["refreshCadence"] != "daily" || first["refreshHours"] != 24 {
		t.Fatalf("first = %#v", first)
	}
	if types[1].(map[string]any)["type"] != "funding" {
		t.Fatalf("second = %#v", types[1])
	}
	if result["totalSignals"] != 9 {
		t.Fatalf("totalSignals = %#v", result["totalSignals"])
	}
}

func TestAutoboundEnrichCompany(t *testing.T) {
	t.Parallel()

	executor := newAutoboundTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/companies/enrich" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("body: %v", err)
		}
		if body["domain"] != "stripe.com" || body["limit"] != float64(10) {
			t.Fatalf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"company":{"name":"Stripe","domain":"stripe.com"},"signals":[{"signal_id":"s1","signal_type":"hiring","company":{"name":"Stripe"},"data":{"roles":2}}],"signal_summary":{"total":1,"by_type":{"hiring":1}},"coverage":{"checked":true}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autobound.enrich_company",
		Credentials: autoboundTestCredentials,
		Input:       map[string]any{"domain": "stripe.com", "limit": 10},
	})
	if err != nil {
		t.Fatalf("enrich_company: %v", err)
	}
	result := out.(map[string]any)
	company := result["company"].(map[string]any)
	if company["name"] != "Stripe" {
		t.Fatalf("company = %#v", company)
	}
	signals := result["signals"].([]any)
	signal := signals[0].(map[string]any)
	if signal["signalId"] != "s1" || signal["data"].(map[string]any)["roles"] != float64(2) {
		t.Fatalf("signal = %#v", signal)
	}
	if result["signalSummary"].(map[string]any)["total"] != 1 {
		t.Fatalf("summary = %#v", result["signalSummary"])
	}
}

func TestAutoboundSearchCompanies(t *testing.T) {
	t.Parallel()

	executor := newAutoboundTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		if len(body["signal_types"].([]any)) != 2 {
			t.Fatalf("signal_types = %#v", body["signal_types"])
		}
		_, _ = io.WriteString(w, `{"companies":[{"name":"Acme","domain":"acme.com","signal_count":2,"signals":[{"signal_id":"s1"}]}],"offset":0,"limit":5,"has_more":true}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autobound.search_companies",
		Credentials: autoboundTestCredentials,
		Input:       map[string]any{"signalTypes": []any{"hiring", "funding"}, "limit": 5},
	})
	if err != nil {
		t.Fatalf("search_companies: %v", err)
	}
	result := out.(map[string]any)
	if result["limit"] != 5 || result["hasMore"] != true {
		t.Fatalf("result = %#v", result)
	}
	company := result["companies"].([]any)[0].(map[string]any)
	if company["name"] != "Acme" || company["signalCount"] != 2 {
		t.Fatalf("company = %#v", company)
	}
}

func TestAutoboundInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAutoboundTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request %s", r.URL.Path)
	})

	for _, tc := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"company identifier", "autobound.enrich_company", map[string]any{}},
		{"contact identifier", "autobound.enrich_contact", map[string]any{}},
		{"search signal types", "autobound.search_companies", map[string]any{}},
		{"contact search signal types", "autobound.search_contacts", map[string]any{"signalTypes": []any{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: autoboundTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAutoboundUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusForbidden, `{"message":"blocked"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"message":"bad input"}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAutoboundTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "autobound.get_account",
				Credentials: autoboundTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAutoboundInvalidJSON(t *testing.T) {
	t.Parallel()

	executor := newAutoboundTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autobound.get_account",
		Credentials: autoboundTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAutoboundCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAutoboundTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "autobound.get_account",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
