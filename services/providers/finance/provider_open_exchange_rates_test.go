package finance

import (
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const openExchangeRatesCredentials = `{"apiKey":"oxr-secret"}`

func newOpenExchangeRatesTestExecutor(t *testing.T, handler http.HandlerFunc) *openExchangeRatesExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpenExchangeRatesExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpenExchangeRatesActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		appID  bool
		output string
	}{
		{"open_exchange_rates.get_currencies", map[string]any{}, "/currencies.json", "", false, `{"USD":"US Dollar"}`},
		{
			"open_exchange_rates.get_latest_rates",
			map[string]any{"base": "EUR", "symbols": []any{"USD", "JPY"}, "showAlternative": true},
			"/latest.json", "app_id=oxr-secret&base=EUR&show_alternative=true&symbols=USD%2CJPY", true,
			`{"rates":{"USD":1.1}}`,
		},
		{
			"open_exchange_rates.get_historical_rates",
			map[string]any{"date": "2024-01-02", "symbols": []any{"USD"}},
			"/historical/2024-01-02.json", "app_id=oxr-secret&symbols=USD", true,
			`{"rates":{"USD":1.08}}`,
		},
		{
			"open_exchange_rates.get_timeseries_rates",
			map[string]any{"startDate": "2024-01-01", "endDate": "2024-01-03"},
			"/time-series.json", "app_id=oxr-secret&end=2024-01-03&start=2024-01-01", true,
			`{"rates":{}}`,
		},
		{
			"open_exchange_rates.convert_currency",
			map[string]any{"amount": 12.5, "from": "USD", "to": "EUR"},
			"/convert/12.5/USD/EUR", "app_id=oxr-secret", true,
			`{"amount":12.5,"result":11.5}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newOpenExchangeRatesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: openExchangeRatesCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestOpenExchangeRatesValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpenExchangeRatesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":true,"description":"invalid_app_id oxr-secret","status":401}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"open_exchange_rates.get_historical_rates", map[string]any{}},
		{"open_exchange_rates.get_timeseries_rates", map[string]any{"startDate": "2024-01-01"}},
		{"open_exchange_rates.get_timeseries_rates", map[string]any{"startDate": "2024-01-05", "endDate": "2024-01-01"}},
		{"open_exchange_rates.convert_currency", map[string]any{"amount": 0, "from": "USD", "to": "EUR"}},
		{"open_exchange_rates.convert_currency", map[string]any{"amount": 1, "from": "USD"}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: openExchangeRatesCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "open_exchange_rates.get_latest_rates", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_exchange_rates.get_latest_rates", Credentials: openExchangeRatesCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "oxr-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_exchange_rates.unknown", Credentials: openExchangeRatesCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpenExchangeRatesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":true,"description":"rate limited"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_exchange_rates.get_latest_rates", Credentials: openExchangeRatesCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	errorPayload := newOpenExchangeRatesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":true,"description":"bad currency"}`))
	})
	_, err = errorPayload.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "open_exchange_rates.get_latest_rates", Credentials: openExchangeRatesCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
