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

const coinmarketcapTestCredentials = `{"apiKey":"cmcap_secret"}`

func newCoinmarketcapTestExecutor(t *testing.T, handler http.HandlerFunc) *CoinmarketcapExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoinmarketcapExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCoinmarketcapActions(t *testing.T) {
	t.Parallel()

	var uris []string
	var gotKey string
	executor := newCoinmarketcapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		uris = append(uris, r.URL.RequestURI())
		gotKey = r.Header.Get("X-CMC_PRO_API_KEY")
		if r.URL.Path == "/v1/key/info" {
			_, _ = io.WriteString(w, `{"status":{"error_code":0},"data":{"plan":"free"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":{"error_code":0},"data":{"id":1}}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		wantURI  string
	}{
		{"coinmarketcap.get_key_info", nil, "/v1/key/info"},
		{"coinmarketcap.get_cryptocurrency_map", map[string]any{"symbol": "BTC", "limit": float64(5)}, "/v1/cryptocurrency/map?limit=5&symbol=BTC"},
		{"coinmarketcap.get_latest_cryptocurrency_quotes", map[string]any{"symbol": "BTC", "convert": "USD"}, "/v1/cryptocurrency/quotes/latest?convert=USD&symbol=BTC"},
		{"coinmarketcap.list_latest_cryptocurrency_listings", map[string]any{"start": float64(1), "limit": float64(10)}, "/v1/cryptocurrency/listings/latest?limit=10&start=1"},
		{"coinmarketcap.get_latest_global_metrics_quotes", map[string]any{"convert": "USD"}, "/v1/global-metrics/quotes/latest?convert=USD"},
		{"coinmarketcap.convert_price", map[string]any{"amount": float64(2), "symbol": "BTC", "convert": "USD"}, "/v1/tools/price-conversion?amount=2&convert=USD&symbol=BTC"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: coinmarketcapTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out.(map[string]any)["status"] == nil {
			t.Fatalf("%s output = %#v", tc.actionID, out)
		}
		if uris[len(uris)-1] != tc.wantURI {
			t.Fatalf("%s uri = %q, want %q", tc.actionID, uris[len(uris)-1], tc.wantURI)
		}
	}
	if gotKey != "cmcap_secret" {
		t.Fatalf("api key header = %q", gotKey)
	}
}

func TestCoinmarketcapErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCoinmarketcapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/key/info":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"status":{"error_code":1001,"error_message":"bad cmcap_secret"}}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"status":{"error_code":1008,"error_message":"slow down"}}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "coinmarketcap.get_key_info", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	for _, input := range []map[string]any{
		{"symbol": "BTC", "id": "1", "convert": "USD"},
		{"symbol": "BTC", "convert": "USD", "convert_id": "2781"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "coinmarketcap.get_latest_cryptocurrency_quotes", Input: input, Credentials: coinmarketcapTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coinmarketcap.convert_price", Input: map[string]any{"symbol": "BTC"}, Credentials: coinmarketcapTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coinmarketcap.get_key_info", Credentials: coinmarketcapTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "cmcap_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coinmarketcap.get_cryptocurrency_map", Credentials: coinmarketcapTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
