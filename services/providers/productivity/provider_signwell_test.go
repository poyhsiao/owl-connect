package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const signwellTestCredentials = `{"apiKey":"signwell-secret"}`

func newSignwellTestExecutor(t *testing.T, handler http.HandlerFunc) *signwellExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSignwellExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSignwellActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotKey, gotBody string
	executor := newSignwellTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("x-api-key")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"id":"doc-1","account":{"id":1}}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
		method string
		path   string
	}{
		{"signwell.get_me", nil, http.MethodGet, "/api/v1/me"},
		{"signwell.get_template", map[string]any{"id": "t1"}, http.MethodGet, "/api/v1/document_templates/t1"},
		{"signwell.get_document", map[string]any{"id": "d1"}, http.MethodGet, "/api/v1/documents/d1"},
		{"signwell.create_document_from_template", map[string]any{"template_id": "t1", "draft": true}, http.MethodPost, "/api/v1/document_templates/documents"},
		{"signwell.send_document", map[string]any{"id": "d1", "subject": "Please sign"}, http.MethodPost, "/api/v1/documents/d1/send"},
		{"signwell.send_document_reminder", map[string]any{"id": "d1", "recipients": []any{"a@example.com"}}, http.MethodPost, "/api/v1/documents/d1/remind"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: signwellTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethod != tc.method || gotPath != tc.path || gotKey != "signwell-secret" {
			t.Fatalf("%s got %s %s key=%s", tc.action, gotMethod, gotPath, gotKey)
		}
		if _, ok := out.(map[string]any)["template_ids"].([]any); !ok {
			t.Fatalf("%s missing template_ids: %#v", tc.action, out)
		}
		if tc.action == "signwell.create_document_from_template" && !strings.Contains(gotBody, `"draft":true`) {
			t.Fatalf("create body = %s", gotBody)
		}
	}
}

func TestSignwellValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSignwellTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"meta":{"message":"invalid signwell-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signwell.get_document", Credentials: signwellTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signwell.send_document", Input: map[string]any{"id": "d1", "expires_in": "soon"}, Credentials: signwellTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signwell.get_me", Credentials: signwellTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "signwell-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "signwell.get_me", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signwell.unknown", Credentials: signwellTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
