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

// TestDefillamaTvlRoutes exercises every route of the tvl definition group.
// Sibling group tickets add their own provider_defillama_<group>_test.go file.
func TestDefillamaTvlRoutes(t *testing.T) {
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
			action:   "get_token_protocols_by_symbol",
			input:    map[string]any{"symbol": "uniswap"},
			path:     "/api/tokenProtocols/uniswap",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_inflows_by_protocol_by_timestamp",
			input:    map[string]any{"protocol": "aave", "timestamp": float64(1700000000)},
			path:     "/api/inflows/aave/1700000000",
			freePath: "",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_chain_assets",
			input:    map[string]any{},
			path:     "/api/chainAssets",
			freePath: "",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_protocols",
			input:    map[string]any{},
			path:     "/api/protocols",
			freePath: "/protocols",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_protocol_by_protocol",
			input:    map[string]any{"protocol": "aave"},
			path:     "/api/protocol/aave",
			freePath: "/protocol/aave",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_v2_historical_chain_tvl",
			input:    map[string]any{},
			path:     "/api/v2/historicalChainTvl",
			freePath: "/v2/historicalChainTvl",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_historical_chain_tvl_by_chain",
			input:    map[string]any{"chain": "Ethereum"},
			path:     "/api/v2/historicalChainTvl/Ethereum",
			freePath: "/v2/historicalChainTvl/Ethereum",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_tvl_by_protocol",
			input:    map[string]any{"protocol": "aave"},
			path:     "/api/tvl/aave",
			freePath: "/tvl/aave",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_chains",
			input:    map[string]any{},
			path:     "/api/v2/chains",
			freePath: "/v2/chains",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_metrics_tvl_protocol_by_protocol",
			input:    map[string]any{"protocol": "aave"},
			path:     "/api/v2/metrics/tvl/protocol/aave",
			freePath: "",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_v2_chart_tvl_protocol_by_protocol",
			input:    map[string]any{"protocol": "aave", "key": "dailyTvl"},
			path:     "/api/v2/chart/tvl/protocol/aave",
			freePath: "",
			query:    url.Values{"key": {"dailyTvl"}},
			wrap:     true,
		},
		{
			action:   "get_v2_chart_tvl_protocol_by_protocol_chain_breakdown",
			input:    map[string]any{"protocol": "aave", "key": "dailyTvl"},
			path:     "/api/v2/chart/tvl/protocol/aave/chain-breakdown",
			freePath: "",
			query:    url.Values{"key": {"dailyTvl"}},
			wrap:     true,
		},
		{
			action:   "get_v2_chart_tvl_protocol_by_protocol_token_breakdown",
			input:    map[string]any{"protocol": "aave", "key": "dailyTvl", "currency": "USD"},
			path:     "/api/v2/chart/tvl/protocol/aave/token-breakdown",
			freePath: "",
			query:    url.Values{"key": {"dailyTvl"}, "currency": {"USD"}},
			wrap:     true,
		},
		{
			action:   "get_v2_metrics_treasury_protocol_by_protocol",
			input:    map[string]any{"protocol": "aave"},
			path:     "/api/v2/metrics/treasury/protocol/aave",
			freePath: "",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_v2_chart_treasury_protocol_by_protocol",
			input:    map[string]any{"protocol": "aave", "key": "dailyTvl"},
			path:     "/api/v2/chart/treasury/protocol/aave",
			freePath: "",
			query:    url.Values{"key": {"dailyTvl"}},
			wrap:     true,
		},
		{
			action:   "get_v2_chart_treasury_protocol_by_protocol_chain_breakdown",
			input:    map[string]any{"protocol": "aave", "key": "dailyTvl"},
			path:     "/api/v2/chart/treasury/protocol/aave/chain-breakdown",
			freePath: "",
			query:    url.Values{"key": {"dailyTvl"}},
			wrap:     true,
		},
		{
			action:   "get_v2_chart_treasury_protocol_by_protocol_token_breakdown",
			input:    map[string]any{"protocol": "aave", "key": "dailyTvl", "currency": "USD"},
			path:     "/api/v2/chart/treasury/protocol/aave/token-breakdown",
			freePath: "",
			query:    url.Values{"key": {"dailyTvl"}, "currency": {"USD"}},
			wrap:     true,
		},
		{
			action:   "get_v2_metrics_oracle",
			input:    map[string]any{},
			path:     "/api/v2/metrics/oracle",
			freePath: "",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_v2_chart_oracle",
			input:    map[string]any{},
			path:     "/api/v2/chart/oracle",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_chart_oracle_chain_breakdown",
			input:    map[string]any{},
			path:     "/api/v2/chart/oracle/chain-breakdown",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_chart_oracle_protocol_breakdown",
			input:    map[string]any{},
			path:     "/api/v2/chart/oracle/protocol-breakdown",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_chart_oracle_protocol_by_protocol",
			input:    map[string]any{"protocol": "aave"},
			path:     "/api/v2/chart/oracle/protocol/aave",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_chart_oracle_protocol_by_protocol_chain_breakdown",
			input:    map[string]any{"protocol": "aave"},
			path:     "/api/v2/chart/oracle/protocol/aave/chain-breakdown",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_chart_oracle_chain_by_chain",
			input:    map[string]any{"chain": "Ethereum"},
			path:     "/api/v2/chart/oracle/chain/Ethereum",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_chart_oracle_chain_by_chain_protocol_breakdown",
			input:    map[string]any{"chain": "Ethereum"},
			path:     "/api/v2/chart/oracle/chain/Ethereum/protocol-breakdown",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_metrics_fork",
			input:    map[string]any{},
			path:     "/api/v2/metrics/fork",
			freePath: "",
			query:    nil,
			wrap:     false,
		},
		{
			action:   "get_v2_chart_fork_protocol_breakdown",
			input:    map[string]any{},
			path:     "/api/v2/chart/fork/protocol-breakdown",
			freePath: "",
			query:    nil,
			wrap:     true,
		},
		{
			action:   "get_v2_chart_fork_protocol_by_protocol",
			input:    map[string]any{"protocol": "aave"},
			path:     "/api/v2/chart/fork/protocol/aave",
			freePath: "",
			query:    nil,
			wrap:     true,
		}}
	if len(cases) != 28 {
		t.Fatalf("tvl cases = %d, want the 28 tvl routes", len(cases))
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

func assertDefillamaWrapped(t *testing.T, out any, wrap bool) {
	t.Helper()

	body, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v, want an object", out)
	}
	if !wrap {
		if body["hello"] != "world" {
			t.Fatalf("output = %#v, want the raw body", out)
		}

		return
	}
	data, ok := body["data"].(map[string]any)
	if !ok || data["hello"] != "world" {
		t.Fatalf("output = %#v, want {data: body}", out)
	}
}
