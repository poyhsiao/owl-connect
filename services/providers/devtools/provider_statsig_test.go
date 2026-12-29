package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const statsigTestCredentials = `{"apiKey":"statsig-secret"}`

func newStatsigTestExecutor(t *testing.T, handler http.HandlerFunc) *statsigExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStatsigExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStatsigActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, path string
		input        map[string]any
	}{
		{"statsig.get_project", "/console/v1/project", nil},
		{"statsig.list_gates", "/console/v1/gates?limit=10", map[string]any{"limit": 10}},
		{"statsig.get_gate", "/console/v1/gates/g1", map[string]any{"id": "g1"}},
		{"statsig.list_dynamic_configs", "/console/v1/dynamic_configs?page=2", map[string]any{"page": 2}},
		{"statsig.get_dynamic_config", "/console/v1/dynamic_configs/d1", map[string]any{"id": "d1"}},
		{"statsig.list_segments", "/console/v1/segments", nil},
		{"statsig.get_segment", "/console/v1/segments/s1", map[string]any{"id": "s1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStatsigTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.path)
				}
				if r.Header.Get("statsig-api-key") != "statsig-secret" || r.Header.Get("statsig-api-version") != statsigAPIVersion {
					t.Errorf("headers = %v", r.Header)
				}
				_, _ = w.Write([]byte(`{"message":"ok","data":[],"pagination":{}}`))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: statsigTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
		})
	}
}

func TestStatsigValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStatsigTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"statsig-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statsig.get_project", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statsig.get_gate", Credentials: statsigTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statsig.get_project", Credentials: statsigTestCredentials})
	if err == nil || strings.Contains(err.Error(), "statsig-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "statsig.unknown", Credentials: statsigTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
