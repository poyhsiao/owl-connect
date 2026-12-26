package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const northbeamTestCredentials = `{"apiKey":"northbeam-secret","clientId":"client-1"}`

func newNorthbeamTestExecutor(t *testing.T, handler http.HandlerFunc) *northbeamExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNorthbeamExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNorthbeamActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"northbeam.list_metrics", nil, "/exports/metrics", "", `{"metrics":[]}`},
		{"northbeam.list_attribution_models", nil, "/exports/attribution-models", "", `{"attribution_models":[]}`},
		{"northbeam.list_breakdowns", nil, "/exports/breakdowns", "", `{"breakdowns":[]}`},
		{"northbeam.list_spend", map[string]any{"date_start": "2026-01-01", "page": 2, "page_size": 50}, "/spend", "date_start=2026-01-01&page=2&page_size=50", `{"data":[],"page":2,"page_size":50,"total_pages":1,"total_count":0}`},
		{"northbeam.list_hourly_spend", map[string]any{"hour_start_iso_begin": "2026-01-01T00:00:00Z"}, "/spend_hourly", "hour_start_iso_begin=2026-01-01T00%3A00%3A00Z", `{"data":[],"page":1,"page_size":50,"total_pages":1,"total_count":0}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNorthbeamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "northbeam-secret" || r.Header.Get("data-client-id") != "client-1" {
					t.Errorf("missing northbeam auth headers")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: northbeamTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNorthbeamValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNorthbeamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"northbeam-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "northbeam.list_metrics", Credentials: `{"apiKey":"northbeam-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "northbeam.list_metrics", Credentials: northbeamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "northbeam-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "northbeam.unknown", Credentials: northbeamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNorthbeamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "northbeam.list_metrics", Credentials: northbeamTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
