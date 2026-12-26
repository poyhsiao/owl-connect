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

const coinrankingTestCredentials = `{"apiKey":"crank_secret"}`

func newCoinrankingTestExecutor(t *testing.T, handler http.HandlerFunc) *CoinrankingExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoinrankingExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCoinrankingActions(t *testing.T) {
	t.Parallel()

	var uris []string
	var gotKey string
	executor := newCoinrankingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		uris = append(uris, r.URL.RequestURI())
		gotKey = r.Header.Get("x-access-token")
		_, _ = io.WriteString(w, `{"status":"success","data":{"stats":{"totalCoins":1},"coins":[{"uuid":"c1"}],"coin":{"uuid":"c1"},"history":[],"currencies":[],"change":"+1%","results":{"coins":[]}}}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		wantURI  string
		wantKey  string
	}{
		{"coinranking.search_suggestions", map[string]any{"query": "btc"}, "/search-suggestions?query=btc", "results"},
		{"coinranking.list_coins", map[string]any{"limit": float64(5)}, "/coins?limit=5", "coins"},
		{"coinranking.get_coin_details", map[string]any{"uuid": "c1"}, "/coin/c1", "coin"},
		{"coinranking.get_coin_price_history", map[string]any{"uuid": "c1", "timePeriod": "7d"}, "/coin/c1/price-history?timePeriod=7d", "history"},
		{"coinranking.get_reference_currencies", nil, "/reference-currencies", "currencies"},
		{"coinranking.get_global_stats", nil, "/stats", "stats"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: coinrankingTestCredentials,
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
	if gotKey != "crank_secret" {
		t.Fatalf("x-access-token = %q", gotKey)
	}
}

func TestCoinrankingErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCoinrankingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stats":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"status":"fail","message":"bad crank_secret"}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"status":"fail","message":"slow down"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "coinranking.get_global_stats", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coinranking.get_coin_details", Input: map[string]any{}, Credentials: coinrankingTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coinranking.get_global_stats", Credentials: coinrankingTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "crank_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coinranking.list_coins", Credentials: coinrankingTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
