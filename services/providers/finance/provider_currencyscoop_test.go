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

func currencyscoopTestExecutor(t *testing.T, handler http.HandlerFunc) *currencyscoopExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCurrencyscoopExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func currencyscoopExecute(executor *currencyscoopExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCurrencyscoopExecutorCurrenciesAndRates(t *testing.T) {
	t.Parallel()
	var requests []string
	executor := currencyscoopTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path+"?"+r.URL.Query().Encode())
		if r.URL.Path == "/currencies" {
			_, _ = io.WriteString(w, `{"meta":{"code":200},"response":[{"id":1,"code":"USD","short_code":"USD","name":"US Dollar"}]}`)
			return
		}
		if r.URL.Path == "/timeseries" {
			_, _ = io.WriteString(w, `{"meta":{"code":200},"response":{"base":"USD","start_date":"2025-01-01","end_date":"2025-01-02","rates":{"2025-01-01":{"EUR":0.9}}}}`)
			return
		}
		if r.URL.Path == "/convert" {
			_, _ = io.WriteString(w, `{"meta":{"code":200},"response":{"timestamp":100,"date":"2025-01-01","from":"USD","to":"EUR","amount":10,"value":9}}`)
			return
		}
		_, _ = io.WriteString(w, `{"meta":{"code":200},"response":{"base":"USD","date":"2025-01-01","rates":{"EUR":0.9}}}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := currencyscoopExecute(executor, "currencyscoop.get_currencies", nil, credentials)
	if err != nil {
		t.Fatalf("currencies: %v", err)
	}
	if out.(map[string]any)["currencies"].([]any)[0].(map[string]any)["shortCode"] != "USD" {
		t.Fatalf("output = %#v", out)
	}
	if _, err := currencyscoopExecute(executor, "currencyscoop.get_latest_rates", map[string]any{
		"base": "USD", "symbols": []any{"EUR"},
	}, credentials); err != nil {
		t.Fatalf("latest: %v", err)
	}
	if _, err := currencyscoopExecute(executor, "currencyscoop.get_historical_rates", map[string]any{
		"date": "2025-01-01", "base": "USD",
	}, credentials); err != nil {
		t.Fatalf("historical: %v", err)
	}
	if _, err := currencyscoopExecute(executor, "currencyscoop.get_timeseries_rates", map[string]any{
		"startDate": "2025-01-01", "endDate": "2025-01-02",
	}, credentials); err != nil {
		t.Fatalf("timeseries: %v", err)
	}
	out, err = currencyscoopExecute(executor, "currencyscoop.convert_currency", map[string]any{
		"from": "USD", "to": "EUR", "amount": float64(10),
	}, credentials)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if out.(map[string]any)["value"] != float64(9) {
		t.Fatalf("output = %#v", out)
	}
	for _, req := range requests {
		if !strings.Contains(req, "api_key=secret") {
			t.Fatalf("api_key missing from %q", req)
		}
	}
	want := "GET /currencies?api_key=secret," +
		"GET /latest?api_key=secret&base=USD&symbols=EUR," +
		"GET /historical?api_key=secret&base=USD&date=2025-01-01," +
		"GET /timeseries?api_key=secret&end_date=2025-01-02&start_date=2025-01-01," +
		"GET /convert?amount=10&api_key=secret&from=USD&to=EUR"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCurrencyscoopExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := currencyscoopTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"currencyscoop.get_historical_rates", map[string]any{}},
		{"currencyscoop.get_timeseries_rates", map[string]any{"startDate": "2025-01-02", "endDate": "2025-01-01"}},
		{"currencyscoop.convert_currency", map[string]any{"from": "USD"}},
		{"currencyscoop.unknown", nil},
	} {
		_, err := currencyscoopExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "currencyscoop.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCurrencyscoopExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := currencyscoopTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := currencyscoopExecute(executor, "currencyscoop.get_currencies", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCurrencyscoopExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"errors":["invalid secret"]}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := currencyscoopTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := currencyscoopExecute(executor, "currencyscoop.get_currencies", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
