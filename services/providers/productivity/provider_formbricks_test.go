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

func formbricksTestExecutor(t *testing.T, handler http.HandlerFunc) *formbricksExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &formbricksExecutor{client: server.Client(), baseURL: server.URL + "/api/v2"}
}

func formbricksExecute(e *formbricksExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fbk-secret"}`,
	})
}

func TestFormbricksExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, key string
	var body map[string]any
	e := formbricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, key = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("x-api-key")
		if method == http.MethodPost || method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch {
		case path == "/api/v2/me":
			_, _ = w.Write([]byte(`{"organizationId":"org1","organizationAccess":{"accessControl":{"read":true,"write":false}},"workspaces":[{"workspaceId":"w1","environmentType":"production","permission":"owner","projectId":"p1","projectName":"Proj"}]}`))
		case path == "/api/v2/management/contact-attribute-keys" && method == http.MethodGet:
			_, _ = w.Write([]byte(`{"data":[{"id":"k1","createdAt":"2026-01-01","updatedAt":"2026-01-01","isUnique":false,"key":"email","type":"text","workspaceId":"w1"}],"meta":{"total":1,"limit":10,"offset":0}}`))
		case path == "/api/v2/management/contacts":
			_, _ = w.Write([]byte(`{"id":"c1","createdAt":"2026-01-01","workspaceId":"w1","attributes":{"email":"a@example.com"}}`))
		default:
			_, _ = w.Write([]byte(`{"id":"k1","createdAt":"2026-01-01","updatedAt":"2026-01-01","isUnique":false,"key":"email","type":"text","workspaceId":"w1"}`))
		}
	})

	out, err := formbricksExecute(e, "formbricks.get_me", nil)
	if err != nil || path != "/api/v2/me" || key != "fbk-secret" || out.(map[string]any)["organizationId"] != "org1" {
		t.Fatalf("get_me: %v %s %s %#v", err, path, key, out)
	}

	out, err = formbricksExecute(e, "formbricks.list_contact_attribute_keys", map[string]any{"workspaceId": "w1", "limit": 10, "order": "asc"})
	if err != nil || query != "limit=10&order=asc&workspaceId=w1" || len(out.(map[string]any)["contactAttributeKeys"].([]any)) != 1 {
		t.Fatalf("list_contact_attribute_keys: %v %s %#v", err, query, out)
	}

	out, err = formbricksExecute(e, "formbricks.get_contact_attribute_key", map[string]any{"contactAttributeKeyId": "k/1"})
	if err != nil || path != "/api/v2/management/contact-attribute-keys/k%2F1" || out.(map[string]any)["contactAttributeKey"].(map[string]any)["key"] != "email" {
		t.Fatalf("get_contact_attribute_key: %v %s %#v", err, path, out)
	}

	out, err = formbricksExecute(e, "formbricks.create_contact_attribute_key", map[string]any{
		"workspaceId": "w1", "key": "email", "name": "Email", "description": "Contact email",
	})
	if err != nil || method != http.MethodPost || body["key"] != "email" || out.(map[string]any)["contactAttributeKey"] == nil {
		t.Fatalf("create_contact_attribute_key: %v %s %#v %#v", err, method, body, out)
	}

	_, err = formbricksExecute(e, "formbricks.update_contact_attribute_key", map[string]any{"contactAttributeKeyId": "k1", "key": "mail"})
	if err != nil || method != http.MethodPut || path != "/api/v2/management/contact-attribute-keys/k1" {
		t.Fatalf("update_contact_attribute_key: %v %s %s", err, method, path)
	}

	_, err = formbricksExecute(e, "formbricks.delete_contact_attribute_key", map[string]any{"contactAttributeKeyId": "k1"})
	if err != nil || method != http.MethodDelete || path != "/api/v2/management/contact-attribute-keys/k1" {
		t.Fatalf("delete_contact_attribute_key: %v %s %s", err, method, path)
	}

	out, err = formbricksExecute(e, "formbricks.create_contact", map[string]any{"workspaceId": "w1", "attributes": map[string]any{"email": "a@example.com"}})
	if err != nil || path != "/api/v2/management/contacts" || out.(map[string]any)["contact"].(map[string]any)["id"] != "c1" {
		t.Fatalf("create_contact: %v %s %#v", err, path, out)
	}
}

func TestFormbricksExecutorValidation(t *testing.T) {
	t.Parallel()
	e := formbricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := formbricksExecute(e, "formbricks.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"formbricks.get_contact_attribute_key", map[string]any{}},
		{"formbricks.create_contact_attribute_key", map[string]any{"key": "k"}},
		{"formbricks.create_contact_attribute_key", map[string]any{"workspaceId": "w1", "key": "k", "name": "n"}},
		{"formbricks.create_contact", map[string]any{"workspaceId": "w1", "attributes": "bad"}},
		{"formbricks.list_contact_attribute_keys", map[string]any{"limit": 251}},
		{"formbricks.list_contact_attribute_keys", map[string]any{"order": "wrong"}},
	} {
		_, err = formbricksExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFormbricksExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := formbricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid fbk-secret"}`))
	})
	_, err := formbricksExecute(e, "formbricks.get_me", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fbk-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := formbricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = formbricksExecute(e429, "formbricks.get_me", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := formbricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`["not-object"]`))
	})
	_, err = formbricksExecute(bad, "formbricks.get_me", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFormbricksExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := formbricksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "formbricks.get_me", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
