package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const controlDTestCredentials = `{"apiKey":"controld-secret"}`

func newControlDTestExecutor(t *testing.T, handler http.HandlerFunc) *controlDExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewControlDExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestControlDActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newControlDTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer controld-secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.URL.Path == "/ip":
			_, _ = io.WriteString(w, `{"success":true,"body":{"ip":"203.0.113.1","type":"IPv4","org":"ISP","country":"US","handler":"default"}}`)
		case r.URL.Path == "/profiles" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"success":true,"body":{"profiles":[{"PK":"p1","name":"Home"}]}}`)
		case r.URL.Path == "/profiles/p1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"success":true,"body":{"PK":"p1","name":"Home"}}`)
		case r.URL.Path == "/profiles/p1/rules" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"success":true,"body":{"rules":[{"PK":"ads.example.com","do":1}]}}`)
		case r.URL.Path == "/profiles/p1/rules" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"success":true}`)
		case r.URL.Path == "/profiles/p1/rules/rule-1" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"success":true,"message":"deleted"}`)
		case r.URL.Path == "/services/categories":
			_, _ = io.WriteString(w, `{"success":true,"body":{"categories":[{"name":"ads"}]}}`)
		case r.URL.Path == "/services/categories/ads":
			_, _ = io.WriteString(w, `{"success":true,"body":{"services":[{"PK":"svc-1"}]}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"control_d.get_current_ip", nil, "ip"},
		{"control_d.list_profiles", map[string]any{"forceOrgId": "org-1"}, "profiles"},
		{"control_d.get_profile", map[string]any{"profileId": "p1"}, "profile"},
		{"control_d.list_service_categories", nil, "categories"},
		{"control_d.list_services_by_category", map[string]any{"category": "ads"}, "services"},
		{"control_d.list_profile_rules", map[string]any{"profileId": "p1"}, "rules"},
		{"control_d.upsert_profile_rule", map[string]any{"profileId": "p1", "do": float64(1), "hostnames": []any{"ads.example.com"}}, "rules"},
		{"control_d.delete_profile_rule", map[string]any{"profileId": "p1", "ruleId": "rule-1"}, "deleted"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: controlDTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(seen) != 9 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestControlDValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newControlDTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"controld-secret failed"}}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"control_d.get_profile", nil, controlDTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"control_d.upsert_profile_rule", map[string]any{"profileId": "p1", "do": float64(2)}, controlDTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"control_d.delete_profile_rule", map[string]any{"profileId": "p1"}, controlDTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"control_d.get_current_ip", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "control_d.get_current_ip", Credentials: controlDTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "controld-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
