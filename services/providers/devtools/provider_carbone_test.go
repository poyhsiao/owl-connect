package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const carboneTestCredentials = `{"apiKey":"test-key"}`

func newCarboneTestExecutor(t *testing.T, handler http.HandlerFunc) *carboneExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCarboneExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCarboneListTemplates(t *testing.T) {
	t.Parallel()

	var path, query, authorization, version string
	executor := newCarboneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		authorization, version = r.Header.Get("Authorization"), r.Header.Get("carbone-version")
		_, _ = w.Write([]byte(`{"templates":[{"id":"t1"}],"pagination":{"cursor":"c1","nextCursor":"c2","limit":10}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "carbone.list_templates",
		Input:       map[string]any{"category": "invoice", "limit": float64(10), "includeVersions": true},
		Credentials: carboneTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_templates: %v", err)
	}
	if path != "/templates" || authorization != "Bearer test-key" || version != "5" {
		t.Fatalf("request = %q %q %q", path, authorization, version)
	}
	for _, fragment := range []string{"category=invoice", "limit=10", "includeVersions=true"} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("query %q missing %q", query, fragment)
		}
	}
	payload := out.(map[string]any)
	if len(payload["templates"].([]any)) != 1 {
		t.Fatalf("templates = %#v", payload["templates"])
	}
	pagination := payload["pagination"].(map[string]any)
	if pagination["cursor"] != "c1" || pagination["nextCursor"] != "c2" || pagination["limit"] != float64(10) {
		t.Fatalf("pagination = %#v", pagination)
	}
}

func TestCarboneUpdateTemplateMetadata(t *testing.T) {
	t.Parallel()

	var method, path, version string
	var body map[string]any
	executor := newCarboneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, version = r.Method, r.URL.Path, r.Header.Get("carbone-version")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"success":true,"template":{"id":"t1","name":"Invoice"}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "carbone.update_template_metadata",
		Input:       map[string]any{"templateIdOrVersionId": "t1", "metadata": map[string]any{"name": "Invoice"}, "carboneVersion": float64(4)},
		Credentials: carboneTestCredentials,
	})
	if err != nil {
		t.Fatalf("update_template_metadata: %v", err)
	}
	if method != http.MethodPatch || path != "/template/t1" || version != "4" {
		t.Fatalf("request = %s %q %q", method, path, version)
	}
	if body["name"] != "Invoice" {
		t.Fatalf("body = %#v", body)
	}
	payload := out.(map[string]any)
	if payload["success"] != true || payload["template"].(map[string]any)["name"] != "Invoice" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestCarboneInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newCarboneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"carbone.delete_template", map[string]any{}},
		{"carbone.list_templates", map[string]any{"carboneVersion": float64(3)}},
		{"carbone.list_templates", map[string]any{"limit": float64(0)}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: carboneTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestCarboneUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newCarboneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "carbone.list_template_tags",
		Credentials: carboneTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestCarboneUpstreamAuthErrors(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		executor := newCarboneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		})

		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "carbone.list_template_tags",
			Credentials: carboneTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	}
}

func TestCarboneCredentialError(t *testing.T) {
	t.Parallel()

	executor := newCarboneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "carbone.list_template_tags"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
