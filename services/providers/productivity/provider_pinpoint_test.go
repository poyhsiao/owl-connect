package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pinpointTestCredentials = `{"apiKey":"pinpoint-secret","subdomain":"acme"}`

func newPinpointTestExecutor(t *testing.T, handler http.HandlerFunc) *pinpointExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPinpointExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v1"
	return executor
}

func TestPinpointActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
	}{
		{
			action: "pinpoint.list_jobs", input: map[string]any{"page": 2, "include": []any{"company"}},
			wantPath: "/api/v1/jobs", response: `{"data":[{"id":"1","type":"jobs"}]}`,
		},
		{
			action: "pinpoint.get_job", input: map[string]any{"id": "1"},
			wantPath: "/api/v1/jobs/1", response: `{"data":{"id":"1","type":"jobs"}}`,
		},
		{
			action: "pinpoint.list_candidates", input: map[string]any{"includeTotal": true},
			wantPath: "/api/v1/candidates", response: `{"data":[]}`,
		},
		{
			action: "pinpoint.get_candidate", input: map[string]any{"id": "c1"},
			wantPath: "/api/v1/candidates/c1", response: `{"data":{"id":"c1"}}`,
		},
		{
			action: "pinpoint.list_applications", wantPath: "/api/v1/applications",
			response: `{"data":[]}`,
		},
		{
			action: "pinpoint.get_application", input: map[string]any{"id": "a1"},
			wantPath: "/api/v1/applications/a1", response: `{"data":{"id":"a1"}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPinpointTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath || r.Header.Get("x-api-key") != "pinpoint-secret" {
					t.Errorf("request = %s %s apiKey=%q", r.Method, r.URL.Path, r.Header.Get("x-api-key"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pinpointTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)["data"]; !ok {
				t.Fatalf("missing JSON:API data: %v", out)
			}
		})
	}
}

func TestPinpointErrors(t *testing.T) {
	t.Parallel()
	executor := newPinpointTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"bad pinpoint-secret"}]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinpoint.list_jobs", Credentials: pinpointTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pinpoint-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pinpoint.list_jobs"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinpoint.get_job", Credentials: pinpointTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinpoint.unknown", Credentials: pinpointTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
