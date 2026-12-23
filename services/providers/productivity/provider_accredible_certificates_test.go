package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const accredibleTestCredentials = `{"apiKey":"test-key"}`

func newAccredibleTestExecutor(t *testing.T, handler http.HandlerFunc) *accredibleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAccredibleCertificatesExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAccredibleActions(t *testing.T) {
	t.Parallel()

	var gotAuth string
	var createBody map[string]any
	executor := newAccredibleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/issuer/all_groups":
			_, _ = w.Write([]byte(`{"groups":[{"id":1,"name":"Group","department_id":2}],"meta":{"current_page":1,"total_count":1}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/issuer/groups/7":
			_, _ = w.Write([]byte(`{"group":{"id":7,"name":"Seven"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/credentials":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &createBody)
			_, _ = w.Write([]byte(`{"credential":{"id":"abc","name":"Cert","recipient":{"id":"r1","email":"a@b.c"},"complete":true}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/credentials/abc":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accredible_certificates.list_groups",
		Credentials: accredibleTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_groups: %v", err)
	}
	groups := out.(map[string]any)["groups"].([]any)
	if groups[0].(map[string]any)["name"] != "Group" {
		t.Fatalf("groups = %#v", groups)
	}
	meta := out.(map[string]any)["meta"].(map[string]any)
	if meta["totalCount"] != float64(1) {
		t.Fatalf("meta = %#v", meta)
	}
	if gotAuth != "Token token=test-key" {
		t.Fatalf("Authorization = %q", gotAuth)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accredible_certificates.get_group",
		Input:       map[string]any{"group_id": float64(7)},
		Credentials: accredibleTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_group: %v", err)
	}
	if out.(map[string]any)["group"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("group = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "accredible_certificates.create_credential",
		Input: map[string]any{
			"group_id":        float64(3),
			"recipient.name":  "Ada",
			"recipient.email": "ada@example.com",
			"meta_data":       nil,
		},
		Credentials: accredibleTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_credential: %v", err)
	}
	credential := out.(map[string]any)["credential"].(map[string]any)
	if credential["id"] != "abc" || credential["complete"] != true {
		t.Fatalf("credential = %#v", credential)
	}
	if createBody["recipient.name"] != "Ada" {
		t.Fatalf("body = %#v", createBody)
	}
	if _, ok := createBody["meta_data"]; ok {
		t.Fatalf("nil field was sent: %#v", createBody)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accredible_certificates.delete_credential",
		Input:       map[string]any{"id": "abc"},
		Credentials: accredibleTestCredentials,
	})
	if err != nil {
		t.Fatalf("delete_credential: %v", err)
	}
	if out.(map[string]any)["deleted"] != true || out.(map[string]any)["credential"] != nil {
		t.Fatalf("delete = %#v", out)
	}
}

func TestAccredibleInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAccredibleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accredible_certificates.get_group",
		Credentials: accredibleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestAccredibleUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newAccredibleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accredible_certificates.list_groups",
		Credentials: accredibleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	executor = newAccredibleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accredible_certificates.list_groups",
		Credentials: accredibleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestAccredibleCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAccredibleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "accredible_certificates.list_groups",
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "accredible_certificates.unknown",
		Credentials: accredibleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
