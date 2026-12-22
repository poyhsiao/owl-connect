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

// TestDefillamaYieldsRoutes exercises every route of the yields definition
// group: 16 actions, of which 2 are reachable without a key and only
// get_lst_rates wraps its body.
func TestDefillamaYieldsRoutes(t *testing.T) {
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
			action:   "get_yields_v1_pools",
			input:    map[string]any{},
			path:     "/yields/v1/pools",
			freePath: "/pools",
			wrap:     false,
		},
		{
			action:   "get_yields_v1_chart_by_pool",
			input:    map[string]any{"pool": "pool-uuid"},
			path:     "/yields/v1/chart/pool-uuid",
			freePath: "/chart/pool-uuid",
			wrap:     false,
		},
		{
			action: "get_yields_v1_pools_borrow",
			input:  map[string]any{},
			path:   "/yields/v1/poolsBorrow",
			wrap:   false,
		},
		{
			action: "get_yields_v1_chart_lend_borrow_by_pool",
			input:  map[string]any{"pool": "pool-uuid"},
			path:   "/yields/v1/chartLendBorrow/pool-uuid",
			wrap:   false,
		},
		{
			action: "get_yields_v2_earn",
			input:  map[string]any{},
			path:   "/yields/v2/earn",
			wrap:   false,
		},
		{
			action: "get_yields_v2_earn_query",
			input: map[string]any{
				"chain":                 []any{"ethereum", "arbitrum"},
				"protocol":              []any{"aave-v3"},
				"stablecoin":            true,
				"single_asset_exposure": false,
				"impermanent_loss_risk": true,
				"min_tvl":               1000.5,
				"page":                  float64(2),
				"limit":                 float64(50),
			},
			path: "/yields/v2/earn/query",
			query: url.Values{
				"chain":                 {"ethereum", "arbitrum"},
				"protocol":              {"aave-v3"},
				"stablecoin":            {"true"},
				"single_asset_exposure": {"false"},
				"impermanent_loss_risk": {"true"},
				"min_tvl":               {"1000.5"},
				"page":                  {"2"},
				"limit":                 {"50"},
			},
			wrap: false,
		},
		{
			action: "get_yields_v2_earn_by_id_history",
			input:  map[string]any{"id": "pool-uuid", "range": "30d"},
			path:   "/yields/v2/earn/pool-uuid/history",
			query:  url.Values{"range": {"30d"}},
			wrap:   false,
		},
		{
			action: "get_yields_v2_earn_verified",
			input:  map[string]any{},
			path:   "/yields/v2/earn/verified",
			wrap:   false,
		},
		{
			action: "get_yields_v2_earn_verified_by_id",
			input:  map[string]any{"id": "pool-uuid"},
			path:   "/yields/v2/earn/verified/pool-uuid",
			wrap:   false,
		},
		{
			action: "get_yields_v2_earn_verified_by_id_history",
			input:  map[string]any{"id": "pool-uuid", "range": "7d"},
			path:   "/yields/v2/earn/verified/pool-uuid/history",
			query:  url.Values{"range": {"7d"}},
			wrap:   false,
		},
		{
			action: "get_yields_v2_borrow_markets",
			input:  map[string]any{},
			path:   "/yields/v2/borrow/markets",
			wrap:   false,
		},
		{
			action: "get_yields_v2_borrow_markets_by_id_history",
			input:  map[string]any{"id": "market-uuid", "range": "90d"},
			path:   "/yields/v2/borrow/markets/market-uuid/history",
			query:  url.Values{"range": {"90d"}},
			wrap:   false,
		},
		{
			action: "get_yields_v2_borrow_routes",
			input:  map[string]any{},
			path:   "/yields/v2/borrow/routes",
			wrap:   false,
		},
		{
			action: "get_yields_v2_loops",
			input:  map[string]any{},
			path:   "/yields/v2/loops",
			wrap:   false,
		},
		{
			action: "get_perp_funding_rates",
			input:  map[string]any{},
			path:   "/api/perpFundingRates",
			wrap:   false,
		},
		{
			action: "get_lst_rates",
			input:  map[string]any{},
			path:   "/api/lstRates",
			wrap:   true,
		},
	}
	if len(cases) != 16 {
		t.Fatalf("yields cases = %d, want the 16 yields routes", len(cases))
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

// TestDefillamaYieldsPathParameters covers the path parameters owned by this
// group: a missing value is rejected before any request, and dot segments
// cannot climb out of the route.
func TestDefillamaYieldsPathParameters(t *testing.T) {
	t.Parallel()
	var requests int
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = io.WriteString(w, `{}`)
	})

	executor := newTestDefillamaExecutor(server)
	ctx := context.Background()
	actions := []string{
		"get_yields_v1_chart_by_pool",
		"get_yields_v1_chart_lend_borrow_by_pool",
		"get_yields_v2_earn_by_id_history",
		"get_yields_v2_earn_verified_by_id",
		"get_yields_v2_earn_verified_by_id_history",
		"get_yields_v2_borrow_markets_by_id_history",
	}

	for _, action := range actions {
		t.Run(action+"/missing", func(t *testing.T) {
			requests = 0
			_, err := executor.Execute(ctx, contract.ExecuteRequest{
				ActionID:    "defillama." + action,
				Input:       map[string]any{},
				Credentials: `{"apiKey":"test-key"}`,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
			if requests != 0 {
				t.Fatalf("missing path parameter reached the network")
			}
		})
	}

	t.Run("dot-segment", func(t *testing.T) {
		requests = 0
		_, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID:    "defillama.get_yields_v1_chart_by_pool",
			Input:       map[string]any{"pool": ".."},
			Credentials: `{"apiKey":"test-key"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
		if requests != 0 {
			t.Fatalf("dot segment reached the network")
		}
	})
}
