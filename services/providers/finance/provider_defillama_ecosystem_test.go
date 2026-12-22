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

// TestDefillamaEcosystemRoutes exercises every route of the ecosystem
// definition group. Every ecosystem route is keyed-only (upstream `free` is
// null), so the keyless path must be rejected before any request is made.
func TestDefillamaEcosystemRoutes(t *testing.T) {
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
			action: "get_emissions",
			input:  map[string]any{},
			path:   "/test-key/api/emissions",
			wrap:   true,
		},
		{
			action: "get_emission_by_protocol",
			input:  map[string]any{"protocol": "ethereum"},
			path:   "/test-key/api/emission/ethereum",
			wrap:   false,
		},
		{
			action: "get_categories",
			input:  map[string]any{},
			path:   "/test-key/api/categories",
			wrap:   false,
		},
		{
			action: "get_forks",
			input:  map[string]any{},
			path:   "/test-key/api/forks",
			wrap:   false,
		},
		{
			action: "get_oracles",
			input:  map[string]any{},
			path:   "/test-key/api/oracles",
			wrap:   false,
		},
		{
			action: "get_hacks",
			input:  map[string]any{},
			path:   "/test-key/api/hacks",
			wrap:   true,
		},
		{
			action: "get_raises",
			input:  map[string]any{},
			path:   "/test-key/api/raises",
			wrap:   false,
		},
		{
			action: "get_treasuries",
			input:  map[string]any{},
			path:   "/test-key/api/treasuries",
			wrap:   true,
		},
		{
			action: "get_entities",
			input:  map[string]any{},
			path:   "/test-key/api/entities",
			wrap:   true,
		},
		{
			action: "get_historical_liquidity_by_token",
			input:  map[string]any{"token": "ethereum"},
			path:   "/test-key/api/historicalLiquidity/ethereum",
			wrap:   true,
		},
		{
			action: "get_bridges_bridges",
			input:  map[string]any{"includeChains": true},
			path:   "/test-key/bridges/bridges",
			query:  url.Values{"includeChains": {"true"}},
			wrap:   false,
		},
		{
			action: "get_bridges_bridge_by_id",
			input:  map[string]any{"id": float64(12)},
			path:   "/test-key/bridges/bridge/12",
			wrap:   false,
		},
		{
			action: "get_bridges_bridgevolume_by_chain",
			input:  map[string]any{"chain": "Ethereum", "id": float64(12)},
			path:   "/test-key/bridges/bridgevolume/Ethereum",
			query:  url.Values{"id": {"12"}},
			wrap:   true,
		},
		{
			action: "get_bridges_bridgedaystats_by_timestamp_by_chain",
			input: map[string]any{
				"timestamp": float64(1700000000),
				"chain":     "Ethereum",
				"id":        float64(12),
			},
			path:  "/test-key/bridges/bridgedaystats/1700000000/Ethereum",
			query: url.Values{"id": {"12"}},
			wrap:  false,
		},
		{
			action: "get_bridges_transactions_by_id",
			input: map[string]any{
				"id":             float64(12),
				"starttimestamp": float64(1),
				"endtimestamp":   float64(2),
				"sourcechain":    "ethereum",
				"address":        "ethereum:0xabc",
				"limit":          float64(100),
			},
			path: "/test-key/bridges/transactions/12",
			query: url.Values{
				"starttimestamp": {"1"},
				"endtimestamp":   {"2"},
				"sourcechain":    {"ethereum"},
				"address":        {"ethereum:0xabc"},
				"limit":          {"100"},
			},
			wrap: true,
		},
		{
			action: "get_usage",
			input:  map[string]any{},
			path:   "/usage/test-key",
			wrap:   false,
		},
		{
			action: "get_rwa_current",
			input:  map[string]any{},
			path:   "/test-key/rwa/current",
			wrap:   true,
		},
		{
			action: "get_rwa_stats",
			input:  map[string]any{},
			path:   "/test-key/rwa/stats",
			wrap:   false,
		},
		{
			action: "get_rwa_list",
			input:  map[string]any{},
			path:   "/test-key/rwa/list",
			wrap:   false,
		},
		{
			action: "get_rwa_chain_by_chain",
			input:  map[string]any{"chain": "Ethereum"},
			path:   "/test-key/rwa/chain/Ethereum",
			wrap:   false,
		},
		{
			action: "get_rwa_chart_chain_by_chain",
			input:  map[string]any{"chain": "Ethereum"},
			path:   "/test-key/rwa/chart/chain/Ethereum",
			wrap:   true,
		},
		{
			action: "get_rwa_chart_chain_breakdown",
			input: map[string]any{
				"key":               "activeMcap",
				"includeStablecoin": true,
				"includeGovernance": false,
			},
			path: "/test-key/rwa/chart/chain-breakdown",
			query: url.Values{
				"key":               {"activeMcap"},
				"includeStablecoin": {"true"},
				"includeGovernance": {"false"},
			},
			wrap: true,
		},
	}
	if len(cases) != 22 {
		t.Fatalf("ecosystem cases = %d, want the 22 ecosystem routes", len(cases))
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			requestPath, requestQuery, requests = "", nil, 0
			out, err := executor.Execute(ctx, contract.ExecuteRequest{
				ActionID:    "defillama." + tc.action,
				Input:       tc.input,
				Credentials: `{"apiKey":"test-key"}`,
			})
			if err != nil {
				t.Fatalf("keyed execute: %v", err)
			}
			if requests != 1 || requestPath != tc.path {
				t.Fatalf("keyed request = %d %q, want 1 request to %q", requests, requestPath, tc.path)
			}
			wantQuery := tc.query
			if wantQuery == nil {
				wantQuery = url.Values{}
			}
			if !reflect.DeepEqual(requestQuery, wantQuery) {
				t.Fatalf("query = %v, want %v", requestQuery, wantQuery)
			}
			assertDefillamaWrapped(t, out, tc.wrap)

			// No ecosystem route has an upstream free path: without a key the
			// action is rejected as invalid input and never reaches the network.
			requestPath, requestQuery, requests = "", nil, 0
			_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "defillama." + tc.action, Input: tc.input})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
			if requests != 0 {
				t.Fatalf("keyed-only route made %d request(s) without a key", requests)
			}
		})
	}
}

// TestDefillamaEcosystemRequiresPathParameters covers the required path
// parameters of the ecosystem group: each missing value is invalid input and
// no request is attempted.
func TestDefillamaEcosystemRequiresPathParameters(t *testing.T) {
	t.Parallel()
	var requests int
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = io.WriteString(w, `{"hello":"world"}`)
	})

	executor := newTestDefillamaExecutor(server)
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "get_emission_by_protocol"},
		{action: "get_emission_by_protocol", input: map[string]any{"protocol": nil}},
		{action: "get_historical_liquidity_by_token"},
		{action: "get_bridges_bridge_by_id"},
		{action: "get_bridges_bridgevolume_by_chain"},
		{action: "get_bridges_bridgedaystats_by_timestamp_by_chain", input: map[string]any{"chain": "Ethereum"}},
		{
			action: "get_bridges_bridgedaystats_by_timestamp_by_chain",
			input:  map[string]any{"timestamp": float64(1700000000)},
		},
		{action: "get_bridges_transactions_by_id"},
		{action: "get_rwa_chain_by_chain"},
		{action: "get_rwa_chart_chain_by_chain"},
	}

	for _, tc := range cases {
		requests = 0
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "defillama." + tc.action,
			Input:       tc.input,
			Credentials: `{"apiKey":"test-key"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
		if requests != 0 {
			t.Fatalf("%s with %v made %d request(s), want none", tc.action, tc.input, requests)
		}
	}
}
