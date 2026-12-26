package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const confluentTestCredentials = `{"apiKey":"confluent-secret","apiKeyId":"key-id"}`

func newConfluentTestExecutor(t *testing.T, handler http.HandlerFunc) *confluentExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewConfluentExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestConfluentResourceActions(t *testing.T) {
	t.Parallel()

	var methods []string
	executor := newConfluentTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.URL.Path == "/org/v2/organizations" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":"org-1","display_name":"Acme"}],"metadata":{"total_size":1}}`)
		case strings.HasPrefix(r.URL.Path, "/org/v2/organizations/"):
			_, _ = io.WriteString(w, `{"id":"org-1","display_name":"Acme"}`)
		case r.URL.Path == "/org/v2/environments" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":"env-1"}],"metadata":{}}`)
		case r.URL.Path == "/org/v2/environments" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"display_name":"Dev"`) {
				t.Errorf("body = %s", body)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"env-2","display_name":"Dev"}`)
		case r.URL.Path == "/org/v2/environments/env-1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"env-1","display_name":"Dev"}`)
		case r.URL.Path == "/org/v2/environments/env-1" && r.Method == http.MethodPatch:
			_, _ = io.WriteString(w, `{"id":"env-1","display_name":"Renamed"}`)
		case r.URL.Path == "/org/v2/environments/env-1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/cmk/v2/clusters":
			if r.URL.Query().Get("environment") != "env-1" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"lkc-1"}],"metadata":{}}`)
		case r.URL.Path == "/cmk/v2/clusters/lkc-1":
			if r.URL.Query().Get("environment") != "env-1" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"id":"lkc-1"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"confluent.list_organizations", map[string]any{"pageSize": float64(10)}, "organizations"},
		{"confluent.get_organization", map[string]any{"organizationId": "org-1"}, "organization"},
		{"confluent.list_environments", nil, "environments"},
		{"confluent.get_environment", map[string]any{"environmentId": "env-1"}, "environment"},
		{"confluent.create_environment", map[string]any{"displayName": "Dev", "governancePackage": "Stream Governance"}, "environment"},
		{"confluent.update_environment", map[string]any{"environmentId": "env-1", "displayName": "Renamed"}, "environment"},
		{"confluent.delete_environment", map[string]any{"environmentId": "env-1"}, "deleted"},
		{"confluent.list_kafka_clusters", map[string]any{"environmentId": "env-1"}, "clusters"},
		{"confluent.get_kafka_cluster", map[string]any{"environmentId": "env-1", "clusterId": "lkc-1"}, "cluster"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: confluentTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(methods) != 9 {
		t.Fatalf("methods = %v", methods)
	}
}

func TestConfluentValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newConfluentTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"key-id confluent-secret failed"}}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"confluent.get_organization", map[string]any{}, confluentTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"confluent.update_environment", map[string]any{"environmentId": "env-1"}, confluentTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"confluent.list_kafka_clusters", map[string]any{}, confluentTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"confluent.list_organizations", nil, `{"apiKey":"confluent-secret"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"confluent.list_organizations", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "confluent.list_organizations", Credentials: confluentTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "confluent-secret") || strings.Contains(got, "key-id") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
