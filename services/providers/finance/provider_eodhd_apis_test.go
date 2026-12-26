package finance

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const eodhdApisTestCredentials = `{"apiKey":"secret-eodhd-token"}`

func newEodhdApisTestExecutor(t *testing.T, handler http.HandlerFunc) *eodhdApisExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEodhdApisExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEodhdApisSearchInstruments(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	var gotPath string
	executor := newEodhdApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.Query()
		_, _ = io.WriteString(w, `[{"Code":"AAPL.US","Name":"Apple"}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eodhd_apis.search_instruments",
		Input: map[string]any{
			"query":     "AAPL",
			"limit":     float64(5),
			"bondsOnly": true,
		},
		Credentials: eodhdApisTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_instruments: %v", err)
	}
	if gotPath != "/search/AAPL" {
		t.Errorf("path = %q", gotPath)
	}
	if gotQuery.Get("api_token") != "secret-eodhd-token" || gotQuery.Get("fmt") != "json" ||
		gotQuery.Get("limit") != "5" || gotQuery.Get("bonds_only") != "1" {
		t.Errorf("query = %v", gotQuery)
	}
	results, ok := out.(map[string]any)["results"].([]any)
	if !ok || len(results) != 1 {
		t.Fatalf("unexpected payload %#v", out)
	}
}

func TestEodhdApisActionRouting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		body   string
	}{
		{"eodhd_apis.list_exchanges", nil, http.MethodGet, "/exchanges-list", `{"exchanges":[{"Code":"US"}]}`},
		{"eodhd_apis.get_real_time_quote", map[string]any{"ticker": "AAPL.US"}, http.MethodGet, "/real-time/AAPL.US", `[{"close":190}]`},
		{"eodhd_apis.get_eod", map[string]any{"ticker": "AAPL.US", "dateFrom": "2024-01-01"}, http.MethodGet, "/eod/AAPL.US", `[{"close":190}]`},
		{"eodhd_apis.get_macro_indicators", map[string]any{"country": "us"}, http.MethodGet, "/macro-indicator/US", `[{"value":3.2}]`},
		{"eodhd_apis.get_ust_yield_rates", map[string]any{"filterYear": float64(2024)}, http.MethodGet, "/ust/yield-rates", `[{"rate":4.1}]`},
		{"eodhd_apis.get_user_info", nil, http.MethodGet, "/user", `{"email":"a@example.com"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath string
			executor := newEodhdApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath = r.Method, r.URL.Path
				_, _ = io.WriteString(w, tc.body)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: eodhdApisTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path {
				t.Errorf("request = %s %s, want %s %s", gotMethod, gotPath, tc.method, tc.path)
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestEodhdApisGetIDMapping(t *testing.T) {
	t.Parallel()

	executor := newEodhdApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/id-mapping" || r.URL.Query().Get("filter[symbol]") != "AAPL" {
			t.Errorf("request = %s %v", r.URL.Path, r.URL.Query())
		}
		_, _ = io.WriteString(w, `[{"symbol":"AAPL"}]`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "eodhd_apis.get_id_mapping",
		Input:       map[string]any{"filterSymbol": "AAPL", "pageLimit": float64(10)},
		Credentials: eodhdApisTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_id_mapping: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eodhd_apis.get_id_mapping", Input: map[string]any{"pageLimit": float64(10)}, Credentials: eodhdApisTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestEodhdApisValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newEodhdApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eodhd_apis.get_eod", Input: map[string]any{}, Credentials: eodhdApisTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eodhd_apis.get_user_info", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eodhd_apis.unknown_action", Credentials: eodhdApisTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	rateLimited := newEodhdApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = rateLimited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eodhd_apis.get_user_info", Credentials: eodhdApisTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	badUpstream := newEodhdApisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid api_token secret-eodhd-token"}`)
	})
	_, err = badUpstream.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eodhd_apis.get_user_info", Credentials: eodhdApisTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-eodhd-token") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
