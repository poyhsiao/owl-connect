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

func currencyapiTestExecutor(t *testing.T, handler http.HandlerFunc) *currencyapiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCurrencyapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func currencyapiExecute(executor *currencyapiExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCurrencyapiExecutorStatusAndCurrencies(t *testing.T) {
	t.Parallel()
	var requests []string
	var apiKey string
	executor := currencyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		apiKey = r.Header.Get("apikey")
		if r.URL.Path == "/v3/status" {
			_, _ = io.WriteString(w, `{"account_id":42,"quotas":{"month":{"total":1000,"used":1,"remaining":999},"grace":{"total":100,"used":0,"remaining":100}}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"USD":{"symbol":"$","name":"US Dollar","symbol_native":"$","decimal_digits":2,"rounding":0,"code":"USD","name_plural":"US dollars","type":"fiat","countries":["US"]}}}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := currencyapiExecute(executor, "currencyapi.get_api_status", nil, credentials)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if out.(map[string]any)["account_id"] != float64(42) {
		t.Fatalf("output = %#v", out)
	}
	out, err = currencyapiExecute(executor, "currencyapi.get_supported_currencies", map[string]any{
		"currencies": []any{"USD"}, "type": "fiat",
	}, credentials)
	if err != nil {
		t.Fatalf("currencies: %v", err)
	}
	if apiKey != "secret" {
		t.Fatalf("apiKey = %q", apiKey)
	}
	if strings.Join(requests, ",") != "GET /v3/status,GET /v3/currencies?currencies=USD&type=fiat" {
		t.Fatalf("requests = %v", requests)
	}
	if out.(map[string]any)["data"].(map[string]any)["USD"].(map[string]any)["code"] != "USD" {
		t.Fatalf("output = %#v", out)
	}
}

func TestCurrencyapiExecutorRatesAndConvert(t *testing.T) {
	t.Parallel()
	var requests []string
	executor := currencyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		_, _ = io.WriteString(w, `{"meta":{"last_updated_at":"2026-01-01"},"data":{"EUR":{"code":"EUR","value":0.9}}}`)
	})
	credentials := `{"apiKey":"secret"}`

	if _, err := currencyapiExecute(executor, "currencyapi.get_latest_rates", map[string]any{
		"base_currency": "USD", "currencies": []any{"EUR"},
	}, credentials); err != nil {
		t.Fatalf("latest: %v", err)
	}
	if _, err := currencyapiExecute(executor, "currencyapi.get_historical_rates", map[string]any{
		"date": "2025-01-01", "base_currency": "USD",
	}, credentials); err != nil {
		t.Fatalf("historical: %v", err)
	}
	out, err := currencyapiExecute(executor, "currencyapi.convert_currency", map[string]any{
		"value": float64(100), "base_currency": "USD", "currencies": []any{"EUR"},
	}, credentials)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if out.(map[string]any)["meta"].(map[string]any)["last_updated_at"] != "2026-01-01" {
		t.Fatalf("output = %#v", out)
	}
	want := "GET /v3/latest?base_currency=USD&currencies=EUR," +
		"GET /v3/historical?base_currency=USD&date=2025-01-01," +
		"GET /v3/convert?base_currency=USD&currencies=EUR&value=100"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCurrencyapiExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := currencyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"currencyapi.get_historical_rates", map[string]any{}},
		{"currencyapi.convert_currency", map[string]any{}},
		{"currencyapi.get_latest_rates", map[string]any{"type": "invalid"}},
		{"currencyapi.get_supported_currencies", map[string]any{"currencies": []any{float64(1)}}},
		{"currencyapi.unknown", nil},
	} {
		_, err := currencyapiExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "currencyapi.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCurrencyapiExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := currencyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := currencyapiExecute(executor, "currencyapi.get_api_status", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCurrencyapiExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusUnprocessableEntity, `{"error":{"message":"invalid"}}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := currencyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := currencyapiExecute(executor, "currencyapi.get_api_status", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
