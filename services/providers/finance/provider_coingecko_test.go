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

const coingeckoTestCredentials = `{"apiKey":"cg_secret","plan":"demo"}`

func newCoingeckoTestExecutor(t *testing.T, handler http.HandlerFunc) *CoingeckoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoingeckoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCoingeckoRoutesAndWrappers(t *testing.T) {
	t.Parallel()

	var uris []string
	var gotAuth string
	executor := newCoingeckoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		uris = append(uris, r.URL.RequestURI())
		gotAuth = r.Header.Get("x-cg-demo-api-key")
		if r.URL.Path == "/simple/price" {
			_, _ = io.WriteString(w, `{"bitcoin":{"usd":1}}`)
			return
		}
		if r.URL.Path == "/coins/markets" || r.URL.Path == "/coins/list" || r.URL.Path == "/coins/bitcoin/ohlc" {
			_, _ = io.WriteString(w, `[{"id":"bitcoin"}]`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"bitcoin","status":{}}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		wantURI  string
		wantKey  string
	}{
		{"coingecko.get_coin", map[string]any{"id": "bitcoin"}, "/coins/bitcoin", "id"},
		{"coingecko.list_coins", nil, "/coins/list", "coins"},
		{"coingecko.get_prices", map[string]any{"vs_currencies": "usd", "ids": "bitcoin"}, "/simple/price?ids=bitcoin&vs_currencies=usd", "prices"},
		{"coingecko.list_coin_markets", map[string]any{"vs_currency": "usd"}, "/coins/markets?vs_currency=usd", "coins"},
		{"coingecko.get_coin_ohlc", map[string]any{"id": "bitcoin", "vs_currency": "usd", "days": float64(1)}, "/coins/bitcoin/ohlc?days=1&vs_currency=usd", "candles"},
		{"coingecko.get_onchain_pool", map[string]any{"network": "eth", "pool_address": "0xabc"}, "/onchain/networks/eth/pools/0xabc", "id"},
		{"coingecko.search_onchain_pools", map[string]any{"query": "pepe"}, "/onchain/search/pools?query=pepe", "id"},
		{"coingecko.get_global_market_data", nil, "/global", "id"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: coingeckoTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out.(map[string]any)[tc.wantKey] == nil {
			t.Fatalf("%s output = %#v", tc.actionID, out)
		}
		if uris[len(uris)-1] != tc.wantURI {
			t.Fatalf("%s uri = %q, want %q", tc.actionID, uris[len(uris)-1], tc.wantURI)
		}
	}
	if gotAuth != "cg_secret" {
		t.Fatalf("auth header = %q", gotAuth)
	}
}

func TestCoingeckoAllActionsAndErrors(t *testing.T) {
	t.Parallel()

	var paths []string
	executor := newCoingeckoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch {
		case r.URL.Path == "/coins/bad":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"status":{"error_message":"bad cg_secret"}}`)
		case r.URL.Path == "/global":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":"slow down"}`)
		case strings.Contains(r.URL.Path, "/coins/markets"), strings.Contains(r.URL.Path, "/list"),
			strings.HasSuffix(r.URL.Path, "/ohlc"), strings.Contains(r.URL.Path, "/categories"),
			strings.Contains(r.URL.Path, "/asset_platforms"), strings.Contains(r.URL.Path, "/supported_vs_currencies"):
			_, _ = io.WriteString(w, `[{"id":"bitcoin"}]`)
		default:
			_, _ = io.WriteString(w, `{"id":"bitcoin"}`)
		}
	})

	cases := map[string]map[string]any{
		"coingecko.get_coin_by_contract":      {"asset_platform_id": "ethereum", "contract_address": "0x1"},
		"coingecko.get_coin_history":          {"id": "bitcoin", "date": "01-01-2025"},
		"coingecko.get_market_chart":          {"id": "bitcoin", "vs_currency": "usd", "days": float64(7)},
		"coingecko.get_market_chart_range":    {"id": "bitcoin", "vs_currency": "usd", "from": float64(1), "to": float64(2)},
		"coingecko.get_onchain_token":         {"network": "eth", "token_address": "0x1"},
		"coingecko.get_onchain_token_info":    {"network": "eth", "token_address": "0x1"},
		"coingecko.list_token_pools":          {"network": "eth", "token_address": "0x1"},
		"coingecko.get_pool_ohlcv":            {"network": "eth", "pool_address": "0x2", "timeframe": "day"},
		"coingecko.list_pool_trades":          {"network": "eth", "pool_address": "0x2"},
		"coingecko.get_token_prices":          {"asset_platform_id": "ethereum", "contract_addresses": "0x1", "vs_currencies": "usd"},
		"coingecko.get_trending":              {},
		"coingecko.list_asset_platforms":      {},
		"coingecko.list_category_markets":     {},
		"coingecko.list_coin_tickers":         {"id": "bitcoin"},
		"coingecko.list_onchain_networks":     {},
		"coingecko.list_supported_currencies": {},
		"coingecko.search":                    {"query": "btc"},
	}
	for actionID, input := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: actionID, Input: input, Credentials: coingeckoTestCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", actionID, err)
		}
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":"cg_secret","plan":"bad"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "coingecko.get_coin", Input: map[string]any{"id": "bitcoin"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coingecko.get_coin", Input: map[string]any{"id": ".."}, Credentials: coingeckoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coingecko.get_coin", Input: map[string]any{}, Credentials: coingeckoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coingecko.get_coin", Input: map[string]any{"id": "bad"}, Credentials: coingeckoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cg_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coingecko.get_global_market_data", Credentials: coingeckoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
