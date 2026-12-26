package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const raygunTestCredentials = `{"apiKey":"raygun-secret"}`

func newRaygunTestExecutor(t *testing.T, handler http.HandlerFunc) *raygunExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRaygunExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRaygunActions(t *testing.T) {
	t.Parallel()

	base := map[string]any{"applicationIdentifier": "app-1", "deploymentIdentifier": "dep-1", "errorGroupIdentifier": "err-1"}
	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		key    string
		list   bool
	}{
		{"raygun.list_applications", map[string]any{"count": 2}, http.MethodGet, "/applications", "applications", true},
		{"raygun.get_application", base, http.MethodGet, "/applications/app-1", "application", false},
		{"raygun.list_deployments", base, http.MethodGet, "/applications/app-1/deployments", "deployments", true},
		{"raygun.get_latest_deployment", base, http.MethodGet, "/applications/app-1/deployments/latest", "deployment", false},
		{"raygun.get_deployment", base, http.MethodGet, "/applications/app-1/deployments/dep-1", "deployment", false},
		{"raygun.create_deployment", map[string]any{"applicationIdentifier": "app-1", "version": "1.0"}, http.MethodPost, "/applications/app-1/deployments", "deployment", false},
		{"raygun.update_deployment", map[string]any{"applicationIdentifier": "app-1", "deploymentIdentifier": "dep-1", "comment": "ok"}, http.MethodPatch, "/applications/app-1/deployments/dep-1", "deployment", false},
		{"raygun.delete_deployment", base, http.MethodDelete, "/applications/app-1/deployments/dep-1", "", false},
		{"raygun.list_error_groups", base, http.MethodGet, "/applications/app-1/error-groups", "errorGroups", true},
		{"raygun.get_error_group", base, http.MethodGet, "/applications/app-1/error-groups/err-1", "errorGroup", false},
	}

	for _, tc := range cases {
		executor := newRaygunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if r.Header.Get("Authorization") != "Bearer raygun-secret" {
				t.Errorf("%s: missing auth", tc.action)
			}
			if tc.action == "raygun.create_deployment" {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body["version"] != "1.0" {
					t.Errorf("create_deployment body = %#v", body)
				}
			}
			w.Header().Set("x-raygun-total-count", "7")
			if tc.list {
				_, _ = w.Write([]byte(`[{"id":"x"}]`))
			} else if tc.method != http.MethodDelete {
				_, _ = w.Write([]byte(`{"id":"x"}`))
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: raygunTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if tc.key != "" {
			if _, ok := record[tc.key]; !ok {
				t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
			}
		} else if record["deleted"] != true {
			t.Fatalf("delete_deployment: %#v", out)
		}
	}
}

func TestRaygunValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRaygunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/applications" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":"bad raygun-secret"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raygun.list_applications", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raygun.get_deployment", Credentials: raygunTestCredentials, Input: map[string]any{"applicationIdentifier": "app-1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raygun.create_deployment", Credentials: raygunTestCredentials, Input: map[string]any{"applicationIdentifier": "app-1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raygun.update_deployment", Credentials: raygunTestCredentials, Input: map[string]any{"applicationIdentifier": "app-1", "deploymentIdentifier": "dep-1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raygun.list_applications", Credentials: raygunTestCredentials})
	if err == nil || strings.Contains(err.Error(), "raygun-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raygun.get_application", Credentials: raygunTestCredentials, Input: map[string]any{"applicationIdentifier": "app-1"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "raygun.unknown", Credentials: raygunTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
