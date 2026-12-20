package services

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
)

// TestDefillamaDimensionsRoutes exercises every route of the dimensions
// definition group: keyed path, free path where the upstream provider offers
// one, query forwarding and wrap behaviour.
func TestDefillamaDimensionsRoutes(t *testing.T) {
	var requestPath string
	var requestQuery url.Values
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		requestPath = r.URL.Path
		requestQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"hello":"world"}`)
	}))
	defer server.Close()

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
			action: "get_overview_derivatives",
			input:  map[string]any{"excludeTotalDataChart": true, "excludeTotalDataChartBreakdown": false},
			path:   "/api/overview/derivatives",
			query:  url.Values{"excludeTotalDataChart": {"true"}, "excludeTotalDataChartBreakdown": {"false"}},
		},
		{
			action: "get_summary_derivatives_by_protocol",
			input:  map[string]any{"protocol": "derivatives-protocol", "excludeTotalDataChart": true},
			path:   "/api/summary/derivatives/derivatives-protocol",
			query:  url.Values{"excludeTotalDataChart": {"true"}},
		},
		{
			action:   "get_overview_dexs",
			input:    map[string]any{"excludeTotalDataChartBreakdown": true},
			path:     "/api/overview/dexs",
			freePath: "/overview/dexs",
			query:    url.Values{"excludeTotalDataChartBreakdown": {"true"}},
		},
		{
			action:   "get_overview_dexs_by_chain",
			input:    map[string]any{"chain": "Ethereum", "excludeTotalDataChart": true},
			path:     "/api/overview/dexs/Ethereum",
			freePath: "/overview/dexs/Ethereum",
			query:    url.Values{"excludeTotalDataChart": {"true"}},
		},
		{
			action:   "get_summary_dexs_by_protocol",
			input:    map[string]any{"protocol": "uniswap"},
			path:     "/api/summary/dexs/uniswap",
			freePath: "/summary/dexs/uniswap",
		},
		{
			action:   "get_overview_options",
			input:    map[string]any{"dataType": "dailyOptionsVolume"},
			path:     "/api/overview/options",
			freePath: "/overview/options",
			query:    url.Values{"dataType": {"dailyOptionsVolume"}},
		},
		{
			action:   "get_overview_options_by_chain",
			input:    map[string]any{"chain": "Ethereum", "dataType": "dailyOptionsVolume"},
			path:     "/api/overview/options/Ethereum",
			freePath: "/overview/options/Ethereum",
			query:    url.Values{"dataType": {"dailyOptionsVolume"}},
		},
		{
			action:   "get_summary_options_by_protocol",
			input:    map[string]any{"protocol": "derive", "dataType": "dailyOptionsVolume"},
			path:     "/api/summary/options/derive",
			freePath: "/summary/options/derive",
			query:    url.Values{"dataType": {"dailyOptionsVolume"}},
		},
		{
			action:   "get_overview_open_interest",
			input:    map[string]any{},
			path:     "/api/overview/open-interest",
			freePath: "/overview/open-interest",
		},
		{
			action:   "get_overview_fees",
			input:    map[string]any{"dataType": "dailyFees"},
			path:     "/api/overview/fees",
			freePath: "/overview/fees",
			query:    url.Values{"dataType": {"dailyFees"}},
		},
		{
			action:   "get_overview_fees_by_chain",
			input:    map[string]any{"chain": "Ethereum", "dataType": "dailyFees"},
			path:     "/api/overview/fees/Ethereum",
			freePath: "/overview/fees/Ethereum",
			query:    url.Values{"dataType": {"dailyFees"}},
		},
		{
			action:   "get_summary_fees_by_protocol",
			input:    map[string]any{"protocol": "aave", "dataType": "dailyFees"},
			path:     "/api/summary/fees/aave",
			freePath: "/summary/fees/aave",
			query:    url.Values{"dataType": {"dailyFees"}},
		},
		{
			action: "get_v2_metrics_by_metric",
			input:  map[string]any{"metric": "fees", "dataType": "dailyFees"},
			path:   "/api/v2/metrics/fees",
			query:  url.Values{"dataType": {"dailyFees"}},
		},
		{
			action: "get_v2_chart_by_metric",
			input:  map[string]any{"metric": "fees", "dataType": "dailyFees"},
			path:   "/api/v2/chart/fees",
			query:  url.Values{"dataType": {"dailyFees"}},
			wrap:   true,
		},
		{
			action: "get_v2_chart_by_metric_chain_breakdown",
			input:  map[string]any{"metric": "fees"},
			path:   "/api/v2/chart/fees/chain-breakdown",
			wrap:   true,
		},
		{
			action: "get_v2_chart_by_metric_protocol_breakdown",
			input:  map[string]any{"metric": "fees"},
			path:   "/api/v2/chart/fees/protocol-breakdown",
			wrap:   true,
		},
		{
			action: "get_v2_metrics_by_metric_chain_by_chain",
			input:  map[string]any{"metric": "fees", "chain": "Ethereum"},
			path:   "/api/v2/metrics/fees/chain/Ethereum",
		},
		{
			action: "get_v2_chart_by_metric_chain_by_chain",
			input:  map[string]any{"metric": "fees", "chain": "Ethereum"},
			path:   "/api/v2/chart/fees/chain/Ethereum",
			wrap:   true,
		},
		{
			action: "get_v2_chart_by_metric_chain_by_chain_protocol_breakdown",
			input:  map[string]any{"metric": "fees", "chain": "Ethereum"},
			path:   "/api/v2/chart/fees/chain/Ethereum/protocol-breakdown",
			wrap:   true,
		},
		{
			action: "get_v2_metrics_by_metric_protocol_by_protocol",
			input:  map[string]any{"metric": "fees", "protocol": "aave"},
			path:   "/api/v2/metrics/fees/protocol/aave",
		},
		{
			action: "get_v2_chart_by_metric_protocol_by_protocol",
			input:  map[string]any{"metric": "fees", "protocol": "aave"},
			path:   "/api/v2/chart/fees/protocol/aave",
			wrap:   true,
		},
		{
			action: "get_v2_chart_by_metric_protocol_by_protocol_chain_breakdown",
			input:  map[string]any{"metric": "fees", "protocol": "aave"},
			path:   "/api/v2/chart/fees/protocol/aave/chain-breakdown",
			wrap:   true,
		},
		{
			action: "get_v2_chart_by_metric_protocol_by_protocol_version_breakdown",
			input:  map[string]any{"metric": "fees", "protocol": "aave"},
			path:   "/api/v2/chart/fees/protocol/aave/version-breakdown",
			wrap:   true,
		},
		{
			action: "get_v2_chart_by_metric_protocol_by_protocol_label_breakdown",
			input:  map[string]any{"metric": "fees", "protocol": "aave"},
			path:   "/api/v2/chart/fees/protocol/aave/label-breakdown",
			wrap:   true,
		},
		{
			action: "get_v2_metrics_by_metric_category_by_category",
			input:  map[string]any{"metric": "fees", "category": "Dexs"},
			path:   "/api/v2/metrics/fees/category/Dexs",
		},
		{
			action: "get_v2_chart_by_metric_category_by_category",
			input:  map[string]any{"metric": "fees", "category": "Dexs"},
			path:   "/api/v2/chart/fees/category/Dexs",
			wrap:   true,
		},
		{
			action: "get_v2_chart_by_metric_category_by_category_chain_breakdown",
			input:  map[string]any{"metric": "fees", "category": "Dexs"},
			path:   "/api/v2/chart/fees/category/Dexs/chain-breakdown",
			wrap:   true,
		},
		{
			action: "get_v2_chart_by_metric_category_by_category_protocol_breakdown",
			input:  map[string]any{"metric": "fees", "category": "Dexs"},
			path:   "/api/v2/chart/fees/category/Dexs/protocol-breakdown",
			wrap:   true,
		},
		{
			action: "get_v2_metrics_by_metric_category_by_category_chain_by_chain",
			input:  map[string]any{"metric": "fees", "category": "Dexs", "chain": "Ethereum"},
			path:   "/api/v2/metrics/fees/category/Dexs/chain/Ethereum",
		},
		{
			action: "get_v2_chart_by_metric_category_by_category_chain_by_chain",
			input:  map[string]any{"metric": "fees", "category": "Dexs", "chain": "Ethereum"},
			path:   "/api/v2/chart/fees/category/Dexs/chain/Ethereum",
			wrap:   true,
		},
		{
			action: "get_v2_chart_by_metric_category_by_category_chain_by_chain_protocol_breakdown",
			input:  map[string]any{"metric": "fees", "category": "Dexs", "chain": "Ethereum"},
			path:   "/api/v2/chart/fees/category/Dexs/chain/Ethereum/protocol-breakdown",
			wrap:   true,
		},
		{
			action: "get_v2_metrics_financial_statement_protocol_by_protocol",
			input:  map[string]any{"protocol": "aave"},
			path:   "/api/v2/metrics/financial-statement/protocol/aave",
		},
	}
	if len(cases) != 32 {
		t.Fatalf("dimensions cases = %d, want the 32 dimensions routes", len(cases))
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			requestPath, requestQuery, requests = "", nil, 0
			out, err := executor.Execute(ctx, ExecuteRequest{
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
				_, err := executor.Execute(ctx, ExecuteRequest{ActionID: "defillama." + tc.action, Input: tc.input})
				assertRuntimeCode(t, err, "invalid_input")
				if requests != 0 {
					t.Fatalf("keyed-only route reached the network without a key")
				}

				return
			}

			requestPath, requestQuery, requests = "", nil, 0
			out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "defillama." + tc.action, Input: tc.input})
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

// TestDefillamaDimensionsPathParameters checks that every path parameter of
// the dimensions group is required and that dot segments are rejected before
// any request is made.
func TestDefillamaDimensionsPathParameters(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = io.WriteString(w, `{"hello":"world"}`)
	}))
	defer server.Close()

	executor := newTestDefillamaExecutor(server)
	ctx := context.Background()
	happyInputs := map[string]map[string]any{
		"get_summary_derivatives_by_protocol":                                           {"protocol": "derivatives-protocol"},
		"get_overview_dexs_by_chain":                                                    {"chain": "Ethereum"},
		"get_summary_dexs_by_protocol":                                                  {"protocol": "uniswap"},
		"get_overview_options_by_chain":                                                 {"chain": "Ethereum"},
		"get_summary_options_by_protocol":                                               {"protocol": "derive"},
		"get_overview_fees_by_chain":                                                    {"chain": "Ethereum"},
		"get_summary_fees_by_protocol":                                                  {"protocol": "aave"},
		"get_v2_metrics_by_metric":                                                      {"metric": "fees"},
		"get_v2_chart_by_metric":                                                        {"metric": "fees"},
		"get_v2_chart_by_metric_chain_breakdown":                                        {"metric": "fees"},
		"get_v2_chart_by_metric_protocol_breakdown":                                     {"metric": "fees"},
		"get_v2_metrics_by_metric_chain_by_chain":                                       {"metric": "fees", "chain": "Ethereum"},
		"get_v2_chart_by_metric_chain_by_chain":                                         {"metric": "fees", "chain": "Ethereum"},
		"get_v2_chart_by_metric_chain_by_chain_protocol_breakdown":                      {"metric": "fees", "chain": "Ethereum"},
		"get_v2_metrics_by_metric_protocol_by_protocol":                                 {"metric": "fees", "protocol": "aave"},
		"get_v2_chart_by_metric_protocol_by_protocol":                                   {"metric": "fees", "protocol": "aave"},
		"get_v2_chart_by_metric_protocol_by_protocol_chain_breakdown":                   {"metric": "fees", "protocol": "aave"},
		"get_v2_chart_by_metric_protocol_by_protocol_version_breakdown":                 {"metric": "fees", "protocol": "aave"},
		"get_v2_chart_by_metric_protocol_by_protocol_label_breakdown":                   {"metric": "fees", "protocol": "aave"},
		"get_v2_metrics_by_metric_category_by_category":                                 {"metric": "fees", "category": "Dexs"},
		"get_v2_chart_by_metric_category_by_category":                                   {"metric": "fees", "category": "Dexs"},
		"get_v2_chart_by_metric_category_by_category_chain_breakdown":                   {"metric": "fees", "category": "Dexs"},
		"get_v2_chart_by_metric_category_by_category_protocol_breakdown":                {"metric": "fees", "category": "Dexs"},
		"get_v2_metrics_by_metric_category_by_category_chain_by_chain":                  {"metric": "fees", "category": "Dexs", "chain": "Ethereum"},
		"get_v2_chart_by_metric_category_by_category_chain_by_chain":                    {"metric": "fees", "category": "Dexs", "chain": "Ethereum"},
		"get_v2_chart_by_metric_category_by_category_chain_by_chain_protocol_breakdown": {"metric": "fees", "category": "Dexs", "chain": "Ethereum"},
		"get_v2_metrics_financial_statement_protocol_by_protocol":                       {"protocol": "aave"},
	}

	for action, input := range happyInputs {
		route, ok := executor.routes[action]
		if !ok {
			t.Fatalf("route %s is missing from the route table", action)
		}
		for _, parameter := range route.Parameters {
			if parameter.In != "path" {
				continue
			}
			t.Run(action+"_missing_"+parameter.Name, func(t *testing.T) {
				requests = 0
				partial := maps.Clone(input)
				delete(partial, parameter.Name)
				_, err := executor.Execute(ctx, ExecuteRequest{
					ActionID:    "defillama." + action,
					Input:       partial,
					Credentials: `{"apiKey":"test-key"}`,
				})
				assertRuntimeCode(t, err, "invalid_input")
				if requests != 0 {
					t.Fatalf("missing %s reached the network", parameter.Name)
				}
			})
		}
	}

	requests = 0
	_, err := executor.Execute(ctx, ExecuteRequest{
		ActionID:    "defillama.get_v2_metrics_by_metric",
		Input:       map[string]any{"metric": ".."},
		Credentials: `{"apiKey":"test-key"}`,
	})
	assertRuntimeCode(t, err, "invalid_input")
	if requests != 0 {
		t.Fatalf("dot segment reached the network")
	}
}
