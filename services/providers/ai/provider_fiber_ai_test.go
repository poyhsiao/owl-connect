package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fiberAiTestExecutor(t *testing.T, handler http.HandlerFunc) *fiberAiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFiberAiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fiberAiExecute(executor *fiberAiExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFiberAiExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  map[string]string
	}{
		{"fiber_ai.get_org_credits", nil, "/v1/get-org-credits", nil},
		{"fiber_ai.get_rate_limits", nil, "/v1/rate-limits", nil},
		{"fiber_ai.list_enum_values", map[string]any{"enumType": "subdivisions", "countryCode": "us"}, "/v1/enums/subdivisions", map[string]string{"countryCode": "US"}},
		{"fiber_ai.list_enum_values", map[string]any{"enumType": "flight_regions"}, "/v1/enums/flight-regions", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action+"_"+tc.path, func(t *testing.T) {
			var method, path string
			var query url.Values
			executor := fiberAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query = r.Method, r.URL.Path, r.URL.Query()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"output":{"ok":true},"chargeInfo":{},"warnings":null,"advice":["tip"]}`))
			})

			out, err := fiberAiExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != http.MethodGet || path != tc.path {
				t.Fatalf("request = %s %s", method, path)
			}
			if got := query.Get("apiKey"); got != "secret" {
				t.Fatalf("apiKey = %q", got)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			record, ok := out.(map[string]any)
			if !ok || record["raw"] == nil {
				t.Fatalf("output = %#v", out)
			}
			if output, ok := record["output"].(map[string]any); !ok || output["ok"] != true {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFiberAiExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := fiberAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"fiber_ai.unknown", nil, contract.ErrActionNotFound.Code},
		{"fiber_ai.list_enum_values", nil, contract.ErrInvalidInput.Code},
		{"fiber_ai.list_enum_values", map[string]any{"enumType": "unknown"}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := fiberAiExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFiberAiExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := fiberAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := fiberAiExecute(executor, "fiber_ai.get_org_credits", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := fiberAiExecute(executor, "fiber_ai.get_org_credits", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := fiberAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	_, err = fiberAiExecute(rateLimited, "fiber_ai.get_org_credits", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
