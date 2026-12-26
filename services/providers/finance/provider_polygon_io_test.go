package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const polygonIOTestCredentials = `{"apiKey":"polygon-secret"}`

func newPolygonIOTestExecutor(t *testing.T, handler http.HandlerFunc) *polygonIOExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPolygonIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPolygonIOActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"polygon_io.list_tickers", map[string]any{"ticker": "AAPL", "active": true, "limit": float64(10)}, "/v3/reference/tickers", "active=true&limit=10&ticker=AAPL"},
		{"polygon_io.get_ticker_details", map[string]any{"ticker": "AAPL", "date": "2026-01-01"}, "/v3/reference/tickers/AAPL", "date=2026-01-01"},
		{"polygon_io.get_previous_day_bar", map[string]any{"ticker": "AAPL", "adjusted": true}, "/v2/aggs/ticker/AAPL/prev", "adjusted=true"},
		{"polygon_io.get_aggregate_bars", map[string]any{"ticker": "AAPL", "multiplier": float64(1), "timespan": "day", "from": "2026-01-01", "to": "2026-02-01"}, "/v2/aggs/ticker/AAPL/range/1/day/2026-01-01/2026-02-01", ""},
		{"polygon_io.get_market_status", map[string]any{}, "/v1/marketstatus/now", ""},
		{"polygon_io.get_daily_open_close", map[string]any{"ticker": "AAPL", "date": "2026-01-02"}, "/v1/open-close/AAPL/2026-01-02", ""},
		{"polygon_io.get_sma", map[string]any{"ticker": "AAPL", "timespan": "day", "window": float64(20)}, "/v1/indicators/sma/AAPL", "timespan=day&window=20"},
		{"polygon_io.list_dividends", map[string]any{"ticker": "AAPL", "limit": float64(5)}, "/stocks/v1/dividends", "limit=5&ticker=AAPL"},
		{"polygon_io.get_option_chain_snapshot", map[string]any{"underlyingTicker": "AAPL", "contractType": "call"}, "/v3/snapshot/options/AAPL", "contract_type=call&underlying_ticker=AAPL"},
		{"polygon_io.list_treasury_yields", map[string]any{"dateGte": "2026-01-01"}, "/fed/v1/treasury-yields", "date.gte=2026-01-01"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var path, query string
			executor := newPolygonIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				values := r.URL.Query()
				if values.Get("apiKey") != "polygon-secret" {
					t.Errorf("missing apiKey query")
				}
				values.Del("apiKey")
				path, query = r.URL.Path, values.Encode()
				_, _ = io.WriteString(w, `{"status":"OK","results":[{"ticker":"AAPL"}]}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: polygonIOTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if path != tc.path || query != tc.query || out == nil {
				t.Fatalf("%s?%s out=%#v", path, query, out)
			}
		})
	}
}

func TestPolygonIOValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPolygonIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"polygon-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"polygon_io.get_ticker_details", map[string]any{}},
		{"polygon_io.get_aggregate_bars", map[string]any{"ticker": "AAPL"}},
		{"polygon_io.list_trades", map[string]any{}},
		{"polygon_io.get_option_chain_snapshot", map[string]any{}},
		{"polygon_io.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: polygonIOTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "polygon_io.get_market_status", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "polygon_io.get_market_status", Credentials: polygonIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "polygon-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPolygonIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "polygon_io.get_market_status", Credentials: polygonIOTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
