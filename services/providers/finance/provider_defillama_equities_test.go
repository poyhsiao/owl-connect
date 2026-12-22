package finance

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

// TestDefillamaEquitiesRoutes exercises every route of the equities definition
// group. Every equities route is keyed (no free host), so each action is run
// once with a credential and once without one.
func TestDefillamaEquitiesRoutes(t *testing.T) {
	t.Parallel()
	var requestPath string
	var requestQuery url.Values
	var requests int
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		requestPath = r.URL.Path
		requestQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"hello":"world"}`)
	})

	executor := newTestDefillamaExecutor(server)
	ctx := context.Background()
	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  url.Values
		wrap   bool
	}{
		{
			action: "get_equities_v1_companies_list",
			input:  map[string]any{},
			path:   "/equities/v1/companies-list",
			wrap:   true,
		},
		{
			action: "get_equities_v1_statements",
			input:  map[string]any{"ticker": "AAPL", "country": "US"},
			path:   "/equities/v1/statements",
			query:  url.Values{"ticker": {"AAPL"}, "country": {"US"}},
			wrap:   false,
		},
		{
			action: "get_equities_v1_dimensions",
			input:  map[string]any{"ticker": "AAPL", "country": "US"},
			path:   "/equities/v1/dimensions",
			query:  url.Values{"ticker": {"AAPL"}, "country": {"US"}},
			wrap:   false,
		},
		{
			action: "get_equities_v1_price_history",
			input:  map[string]any{"ticker": "AAPL", "country": "US", "timeframe": "1M"},
			path:   "/equities/v1/price-history",
			query:  url.Values{"ticker": {"AAPL"}, "country": {"US"}, "timeframe": {"1M"}},
			wrap:   true,
		},
		{
			action: "get_equities_v1_ohlcv",
			input:  map[string]any{"ticker": "AAPL", "country": "US", "timeframe": "1D"},
			path:   "/equities/v1/ohlcv",
			query:  url.Values{"ticker": {"AAPL"}, "country": {"US"}, "timeframe": {"1D"}},
			wrap:   true,
		},
		{
			action: "get_equities_v1_summary",
			input:  map[string]any{"ticker": "AAPL", "country": "US"},
			path:   "/equities/v1/summary",
			query:  url.Values{"ticker": {"AAPL"}, "country": {"US"}},
			wrap:   false,
		},
		{
			action: "get_equities_v1_filings",
			input:  map[string]any{"ticker": "AAPL", "country": "US"},
			path:   "/equities/v1/filings",
			query:  url.Values{"ticker": {"AAPL"}, "country": {"US"}},
			wrap:   true,
		},
		{
			action: "get_equities_v1_onchain",
			input:  map[string]any{"ticker": "AAPL", "country": "US"},
			path:   "/equities/v1/onchain",
			query:  url.Values{"ticker": {"AAPL"}, "country": {"US"}},
			wrap:   false,
		},
		{
			action: "get_equities_v1_sectors",
			input:  map[string]any{},
			path:   "/equities/v1/sectors",
			wrap:   true,
		},
		{
			action: "get_equities_v1_sectors_overview",
			input:  map[string]any{},
			path:   "/equities/v1/sectors-overview",
			wrap:   false,
		},
		{
			action: "get_equities_v1_sector",
			input:  map[string]any{"sector": "technology"},
			path:   "/equities/v1/sector",
			query:  url.Values{"sector": {"technology"}},
			wrap:   false,
		},
		{
			action: "get_equities_v1_industries",
			input:  map[string]any{},
			path:   "/equities/v1/industries",
			wrap:   true,
		},
		{
			action: "get_equities_v1_earnings_calendar",
			input:  map[string]any{"ticker": "AAPL", "limit": float64(5)},
			path:   "/equities/v1/earnings-calendar",
			query:  url.Values{"ticker": {"AAPL"}, "limit": {"5"}},
			wrap:   true,
		},
		{
			action: "get_pre_ipo_v1_companies_list",
			input:  map[string]any{},
			path:   "/pre-ipo/v1/companies-list",
			wrap:   false,
		},
		{
			action: "get_pre_ipo_v1_valuations",
			input:  map[string]any{"company": "openai"},
			path:   "/pre-ipo/v1/valuations",
			query:  url.Values{"company": {"openai"}},
			wrap:   false,
		},
		{
			action: "get_pre_ipo_v1_raises",
			input:  map[string]any{"company": "openai"},
			path:   "/pre-ipo/v1/raises",
			query:  url.Values{"company": {"openai"}},
			wrap:   false,
		},
		{
			action: "get_pre_ipo_v1_summary",
			input:  map[string]any{"company": "openai"},
			path:   "/pre-ipo/v1/summary",
			query:  url.Values{"company": {"openai"}},
			wrap:   false,
		},
		{
			action: "get_pre_ipo_v1_integrations",
			input:  map[string]any{"company": "openai"},
			path:   "/pre-ipo/v1/integrations",
			query:  url.Values{"company": {"openai"}},
			wrap:   false,
		},
	}
	if len(cases) != 18 {
		t.Fatalf("equities cases = %d, want the 18 equities routes", len(cases))
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			route, ok := defillamaRoutes()[tc.action]
			if !ok {
				t.Fatalf("route %s is missing from the route table", tc.action)
			}
			if route.Free != nil {
				t.Fatalf("route %s has a free host, want a keyed-only equities route", tc.action)
			}

			requestPath, requestQuery, requests = "", nil, 0
			out, err := executor.Execute(ctx, contract.ExecuteRequest{
				ActionID:    "defillama." + tc.action,
				Input:       tc.input,
				Credentials: `{"apiKey":"test-key"}`,
			})
			if err != nil {
				t.Fatalf("keyed execute: %v", err)
			}
			if requests != 1 || requestPath != "/test-key"+tc.path {
				t.Fatalf("keyed request = %d %q, want 1 request to /test-key%s", requests, requestPath, tc.path)
			}
			wantQuery := tc.query
			if wantQuery == nil {
				wantQuery = url.Values{}
			}
			if !reflect.DeepEqual(requestQuery, wantQuery) {
				t.Fatalf("query = %v, want %v", requestQuery, wantQuery)
			}
			assertDefillamaWrapped(t, out, tc.wrap)

			requestPath, requests = "", 0
			_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "defillama." + tc.action, Input: tc.input})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
			if requests != 0 {
				t.Fatalf("keyed-only route reached the network without a key")
			}
		})
	}
}

// TestDefillamaEquitiesRequiredParameters checks how the group's required query
// parameters reach the request. The upstream executor fills query parameters
// from the input but does not validate them (only path placeholders are
// required), so an omitted parameter is simply absent rather than invented.
func TestDefillamaEquitiesRequiredParameters(t *testing.T) {
	t.Parallel()
	var requestQuery url.Values
	var requests int
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		requestQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{}`)
	})

	executor := newTestDefillamaExecutor(server)
	ctx := context.Background()
	cases := []struct {
		action   string
		required url.Values
	}{
		{action: "get_equities_v1_statements", required: url.Values{"ticker": {"AAPL"}, "country": {"US"}}},
		{action: "get_equities_v1_dimensions", required: url.Values{"ticker": {"AAPL"}, "country": {"US"}}},
		{action: "get_equities_v1_price_history", required: url.Values{"ticker": {"AAPL"}, "country": {"US"}}},
		{action: "get_equities_v1_ohlcv", required: url.Values{"ticker": {"AAPL"}, "country": {"US"}}},
		{action: "get_equities_v1_summary", required: url.Values{"ticker": {"AAPL"}, "country": {"US"}}},
		{action: "get_equities_v1_filings", required: url.Values{"ticker": {"AAPL"}, "country": {"US"}}},
		{action: "get_equities_v1_onchain", required: url.Values{"ticker": {"AAPL"}, "country": {"US"}}},
		{action: "get_equities_v1_sector", required: url.Values{"sector": {"technology"}}},
		{action: "get_pre_ipo_v1_valuations", required: url.Values{"company": {"openai"}}},
		{action: "get_pre_ipo_v1_raises", required: url.Values{"company": {"openai"}}},
		{action: "get_pre_ipo_v1_summary", required: url.Values{"company": {"openai"}}},
		{action: "get_pre_ipo_v1_integrations", required: url.Values{"company": {"openai"}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			input := map[string]any{}
			for name, values := range tc.required {
				input[name] = values[0]
			}

			requestQuery, requests = nil, 0
			if _, err := executor.Execute(ctx, contract.ExecuteRequest{
				ActionID:    "defillama." + tc.action,
				Input:       input,
				Credentials: `{"apiKey":"test-key"}`,
			}); err != nil {
				t.Fatalf("execute: %v", err)
			}
			if requests != 1 || !reflect.DeepEqual(requestQuery, tc.required) {
				t.Fatalf("request = %d %v, want 1 request with %v", requests, requestQuery, tc.required)
			}

			requestQuery, requests = nil, 0
			if _, err := executor.Execute(ctx, contract.ExecuteRequest{
				ActionID:    "defillama." + tc.action,
				Credentials: `{"apiKey":"test-key"}`,
			}); err != nil {
				t.Fatalf("execute without parameters: %v", err)
			}
			if requests != 1 || len(requestQuery) != 0 {
				t.Fatalf("request = %d %v, want 1 request with no query", requests, requestQuery)
			}
		})
	}
}

// TestDefillamaEquitiesCredentialErrors covers the keyed-only failure modes of
// the group: a missing, malformed, or blank credential never reaches the
// network.
func TestDefillamaEquitiesCredentialErrors(t *testing.T) {
	t.Parallel()
	var requests int
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = io.WriteString(w, `{}`)
	})

	executor := newTestDefillamaExecutor(server)
	request := contract.ExecuteRequest{
		ActionID: "defillama.get_equities_v1_summary",
		Input:    map[string]any{"ticker": "AAPL", "country": "US"},
	}

	for _, tc := range []struct {
		name        string
		credentials string
	}{
		{name: "missing"},
		{name: "malformed", credentials: "not-json"},
		{name: "blank key", credentials: `{"apiKey":"   "}`},
		{name: "no api key field", credentials: `{"other":"value"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests = 0
			request.Credentials = tc.credentials
			_, err := executor.Execute(context.Background(), request)
			if tc.credentials == "not-json" {
				providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
			if requests != 0 {
				t.Fatalf("invalid credential reached the network")
			}
		})
	}
}
