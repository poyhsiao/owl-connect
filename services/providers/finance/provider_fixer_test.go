package finance

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"
)

func fixerTestExecutor(t *testing.T, handler http.HandlerFunc) *fixerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFixerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.now = func() time.Time { return time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC) }

	return executor
}

func fixerExecute(executor *fixerExecutor, action string, input map[string]any) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"secret"}`,
	})
}

func TestFixerExecutorLatestRatesSendsQuery(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := fixerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/latest" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"success":true,"timestamp":1,"base":"EUR","date":"2026-12-22","rates":{"USD":1.1}}`)
	})

	out, err := fixerExecute(executor, "fixer.get_latest_rates", map[string]any{
		"base":    "EUR",
		"symbols": []any{"USD", "TWD"},
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("access_key") != "secret" || lastQuery.Get("base") != "EUR" || lastQuery.Get("symbols") != "USD,TWD" {
		t.Fatalf("query = %#v", lastQuery)
	}
	if out.(map[string]any)["base"] != "EUR" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFixerExecutorHistoricalRatesUsesDatePath(t *testing.T) {
	t.Parallel()
	var lastPath string
	executor := fixerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		_, _ = io.WriteString(w, `{"success":true,"historical":true,"timestamp":1,"base":"EUR","date":"2026-01-02","rates":{"USD":1.1}}`)
	})

	if _, err := fixerExecute(executor, "fixer.get_historical_rates", map[string]any{"date": "2026-01-02"}); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/2026-01-02" {
		t.Fatalf("path = %q", lastPath)
	}
}

func TestFixerExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := fixerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"fixer.get_historical_rates", map[string]any{}},
		{"fixer.get_historical_rates", map[string]any{"date": "2026-13-01"}},
		{"fixer.get_historical_rates", map[string]any{"date": "2030-01-01"}},
		{"fixer.get_latest_rates", map[string]any{"base": "EU"}},
		{"fixer.get_latest_rates", map[string]any{"base": "eur"}},
		{"fixer.get_latest_rates", map[string]any{"symbols": []any{"USD", 1}}},
	}
	for _, test := range cases {
		_, err := fixerExecute(executor, test.action, test.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := fixerExecute(executor, "fixer.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestFixerExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"success":false,"error":{"type":"monthly_limit_reached","info":"quota"}}`, "rate_limited"},
		{"invalid key", http.StatusOK, `{"success":false,"error":{"type":"invalid_access_key","info":"bad key"}}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := fixerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := fixerExecute(executor, "fixer.get_supported_symbols", nil)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestFixerExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := fixerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "fixer.get_supported_symbols",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
