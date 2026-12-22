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

// TestDefillamaMarketsRoutes exercises every route of the markets definition
// group, on both the keyed and the free (no credential) path.
func TestDefillamaMarketsRoutes(t *testing.T) {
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
		action   string
		input    map[string]any
		path     string
		freePath string
		query    url.Values
		wrap     bool
	}{
		{
			action:   "get_stablecoins_stablecoindominance_by_chain",
			input:    map[string]any{"chain": "Ethereum", "stablecoin": float64(1)},
			path:     "/stablecoins/stablecoindominance/Ethereum",
			freePath: "",
			query:    url.Values{"stablecoin": {"1"}},
			wrap:     true,
		},
		{
			action:   "get_etfs_snapshot",
			input:    map[string]any{},
			path:     "/etfs/snapshot",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_etfs_flows",
			input:    map[string]any{},
			path:     "/etfs/flows",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_fdv_performance_by_period",
			input:    map[string]any{"period": "30d"},
			path:     "/fdv/performance/30d",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_coins_prices_current_by_coins",
			input:    map[string]any{"coins": "ethereum:0xabc"},
			path:     "/coins/prices/current/ethereum:0xabc",
			freePath: "/prices/current/ethereum:0xabc",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_coins_prices_historical_by_timestamp_by_coins",
			input:    map[string]any{"coins": "ethereum:0xabc", "timestamp": float64(1700000000)},
			path:     "/coins/prices/historical/1700000000/ethereum:0xabc",
			freePath: "/prices/historical/1700000000/ethereum:0xabc",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_coins_batch_historical",
			input:    map[string]any{"coins": "ethereum:0xabc"},
			path:     "/coins/batchHistorical",
			freePath: "/batchHistorical",
			query:    url.Values{"coins": {"ethereum:0xabc"}},
			wrap:     false,
		},
		{
			action: "get_coins_chart_by_coins",
			input: map[string]any{
				"coins":  "ethereum:0xabc",
				"start":  float64(100),
				"end":    float64(200),
				"span":   float64(10),
				"period": "1d",
			},
			path:     "/coins/chart/ethereum:0xabc",
			freePath: "/chart/ethereum:0xabc",
			query: url.Values{
				"start":  {"100"},
				"end":    {"200"},
				"span":   {"10"},
				"period": {"1d"},
			},
			wrap: false,
		},
		{
			action: "get_coins_percentage_by_coins",
			input: map[string]any{
				"coins":       "ethereum:0xabc",
				"timestamp":   float64(1700000000),
				"lookForward": true,
				"period":      "1d",
			},
			path:     "/coins/percentage/ethereum:0xabc",
			freePath: "/percentage/ethereum:0xabc",
			query: url.Values{
				"timestamp":   {"1700000000"},
				"lookForward": {"true"},
				"period":      {"1d"},
			},
			wrap: false,
		},
		{
			action:   "get_coins_prices_first_by_coins",
			input:    map[string]any{"coins": "ethereum:0xabc"},
			path:     "/coins/prices/first/ethereum:0xabc",
			freePath: "/prices/first/ethereum:0xabc",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_coins_block_by_chain_by_timestamp",
			input:    map[string]any{"chain": "Ethereum", "timestamp": float64(1700000000)},
			path:     "/coins/block/Ethereum/1700000000",
			freePath: "/block/Ethereum/1700000000",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_stablecoins_stablecoins",
			input:    map[string]any{"includePrices": true},
			path:     "/stablecoins/stablecoins",
			freePath: "/stablecoins",
			query:    url.Values{"includePrices": {"true"}},
			wrap:     false,
		},
		{
			action:   "get_stablecoins_stablecoincharts_all",
			input:    map[string]any{"stablecoin": float64(1)},
			path:     "/stablecoins/stablecoincharts/all",
			freePath: "/stablecoincharts/all",
			query:    url.Values{"stablecoin": {"1"}},
			wrap:     true,
		},
		{
			action:   "get_stablecoins_stablecoincharts_by_chain",
			input:    map[string]any{"chain": "Ethereum", "stablecoin": float64(1)},
			path:     "/stablecoins/stablecoincharts/Ethereum",
			freePath: "/stablecoincharts/Ethereum",
			query:    url.Values{"stablecoin": {"1"}},
			wrap:     true,
		},
		{
			action:   "get_stablecoins_stablecoin_by_asset",
			input:    map[string]any{"asset": float64(1)},
			path:     "/stablecoins/stablecoin/1",
			freePath: "/stablecoin/1",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_stablecoins_stablecoinchains",
			input:    map[string]any{},
			path:     "/stablecoins/stablecoinchains",
			freePath: "/stablecoinchains",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_stablecoins_stablecoinprices",
			input:    map[string]any{},
			path:     "/stablecoins/stablecoinprices",
			freePath: "/stablecoinprices",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_dat_institutions",
			input:    map[string]any{},
			path:     "/dat/institutions",
			freePath: "",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_dat_institutions_by_symbol",
			input:    map[string]any{"symbol": "AAPL"},
			path:     "/dat/institutions/AAPL",
			freePath: "",
			query:    nil,
			wrap:     false,
		},
	}
	if len(cases) != 19 {
		t.Fatalf("markets cases = %d, want the 19 markets routes", len(cases))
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

			if tc.freePath == "" {
				requestPath, requests = "", 0
				_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "defillama." + tc.action, Input: tc.input})
				providertest.AssertRuntimeCode(t, err, "invalid_input")
				if requests != 0 {
					t.Fatalf("keyed-only route reached the network without a key")
				}

				return
			}

			requestPath, requestQuery, requests = "", nil, 0
			out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "defillama." + tc.action, Input: tc.input})
			if err != nil {
				t.Fatalf("free execute: %v", err)
			}
			if requests != 1 || requestPath != tc.freePath {
				t.Fatalf("free request = %d %q, want 1 request to %q", requests, requestPath, tc.freePath)
			}
			if !reflect.DeepEqual(requestQuery, wantQuery) {
				t.Fatalf("free query = %v, want %v", requestQuery, wantQuery)
			}
			assertDefillamaWrapped(t, out, tc.wrap)
		})
	}
}

// TestDefillamaMarketsRequiredParameters covers the path parameters that are
// mandatory for the markets group: a missing value is invalid_input and never
// reaches the network.
func TestDefillamaMarketsRequiredParameters(t *testing.T) {
	t.Parallel()
	var requests int
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = io.WriteString(w, `{"hello":"world"}`)
	})

	executor := newTestDefillamaExecutor(server)
	ctx := context.Background()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "get_stablecoins_stablecoindominance_by_chain", input: map[string]any{}},
		{action: "get_fdv_performance_by_period", input: map[string]any{}},
		{action: "get_coins_prices_current_by_coins", input: map[string]any{}},
		{action: "get_coins_prices_historical_by_timestamp_by_coins", input: map[string]any{"coins": "ethereum:0xabc"}},
		{action: "get_coins_chart_by_coins", input: map[string]any{}},
		{action: "get_coins_percentage_by_coins", input: map[string]any{}},
		{action: "get_coins_prices_first_by_coins", input: map[string]any{}},
		{action: "get_coins_block_by_chain_by_timestamp", input: map[string]any{"chain": "Ethereum"}},
		{action: "get_stablecoins_stablecoincharts_by_chain", input: map[string]any{}},
		{action: "get_stablecoins_stablecoin_by_asset", input: map[string]any{}},
		{action: "get_dat_institutions_by_symbol", input: map[string]any{}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			requests = 0
			_, err := executor.Execute(ctx, contract.ExecuteRequest{
				ActionID:    "defillama." + tc.action,
				Input:       tc.input,
				Credentials: `{"apiKey":"test-key"}`,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
			if requests != 0 {
				t.Fatalf("missing path parameter reached the network")
			}
		})
	}
}
