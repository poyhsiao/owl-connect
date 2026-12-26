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

const marketstackCredentials = `{"apiKey":"ms-secret"}`

func newMarketstackTestExecutor(t *testing.T, handler http.HandlerFunc) *marketstackExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMarketstackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMarketstackActions(t *testing.T) {
	t.Parallel()

	var calls []string
	executor := newMarketstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		_, _ = io.WriteString(w, `{"data":[{"symbol":"AAPL"}],"pagination":{"count":1,"limit":10,"total":1,"offset":0}}`)
	})
	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"marketstack.list_tickers", map[string]any{"limit": 10}, "tickers"},
		{"marketstack.get_ticker_info", map[string]any{"ticker": "AAPL"}, "ticker"},
		{"marketstack.get_latest_eod", map[string]any{"symbol": "AAPL"}, "eod"},
		{"marketstack.get_historical_eod", map[string]any{"symbols": "AAPL", "dateFrom": "2026-01-01"}, "eod"},
		{"marketstack.list_exchanges", map[string]any{"search": "NASDAQ"}, "exchanges"},
		{"marketstack.list_currencies", nil, "currencies"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: marketstackCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
	if !strings.Contains(calls[0], "access_key=ms-secret") || !strings.Contains(calls[3], "date_from=2026-01-01") {
		t.Fatalf("calls = %#v", calls)
	}
}

func TestMarketstackValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMarketstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "marketstack.get_ticker_info"},
		{ActionID: "marketstack.get_latest_eod"},
		{ActionID: "marketstack.get_historical_eod"},
	} {
		request.Credentials = marketstackCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "marketstack.unknown", Credentials: marketstackCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "marketstack.list_currencies"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMarketstackUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusOK, `{"error":{"message":"ms-secret invalid"}}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"slow"}}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"access_key ms-secret rejected"}}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMarketstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "marketstack.list_currencies", Credentials: marketstackCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "ms-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
