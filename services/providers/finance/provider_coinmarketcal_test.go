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

const coinmarketcalTestCredentials = `{"apiKey":"cmc_secret"}`

func newCoinmarketcalTestExecutor(t *testing.T, handler http.HandlerFunc) *CoinmarketcalExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoinmarketcalExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCoinmarketcalActions(t *testing.T) {
	t.Parallel()

	var uris []string
	var gotKey string
	executor := newCoinmarketcalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		uris = append(uris, r.URL.RequestURI())
		gotKey = r.Header.Get("x-api-key")
		_, _ = io.WriteString(w, `{"status":{"code":200},"body":[{"id":"e1"}]}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		wantURI  string
		wantKey  string
	}{
		{"coinmarketcal.list_event_categories", nil, "/categories", "categories"},
		{"coinmarketcal.list_coins", nil, "/coins", "coins"},
		{"coinmarketcal.list_events", map[string]any{"page": float64(2), "coins": "btc"}, "/events?coins=btc&page=2", "events"},
		{"coinmarketcal.list_ranked_events", map[string]any{"ranking": "trending"}, "/events?sortBy=trending_events", "events"},
		{"coinmarketcal.list_confirmed_events", nil, "/events?showOnly=confirmed_by_representatives", "events"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: coinmarketcalTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		payload := out.(map[string]any)
		if payload[tc.wantKey] == nil || payload["status"] == nil {
			t.Fatalf("%s output = %#v", tc.actionID, payload)
		}
		if uris[len(uris)-1] != tc.wantURI {
			t.Fatalf("%s uri = %q, want %q", tc.actionID, uris[len(uris)-1], tc.wantURI)
		}
	}
	if gotKey != "cmc_secret" {
		t.Fatalf("x-api-key = %q", gotKey)
	}
}

func TestCoinmarketcalErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCoinmarketcalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/categories":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"bad cmc_secret"}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "coinmarketcal.list_coins", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coinmarketcal.list_ranked_events", Input: map[string]any{"ranking": "invalid"}, Credentials: coinmarketcalTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coinmarketcal.list_event_categories", Credentials: coinmarketcalTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cmc_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coinmarketcal.list_events", Credentials: coinmarketcalTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
