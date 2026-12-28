package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

func newVitallyTestExecutor(t *testing.T, handler http.HandlerFunc) *vitallyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVitallyExecutor()
	executor.client, executor.baseURL, executor.overrideBaseURL = server.Client(), server.URL, true
	return executor
}

func vitallyExecute(executor *vitallyExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

func TestVitallyActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotMethod, gotAuth, gotBody, gotQuery string
	executor := newVitallyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotAuth, gotQuery = r.URL.Path, r.Method, r.Header.Get("Authorization"), r.URL.RawQuery
		body := make([]byte, r.ContentLength)
		if r.ContentLength > 0 {
			_, _ = r.Body.Read(body)
		}
		gotBody = string(body)
		_, _ = w.Write([]byte(`{"results":[{"externalId":"u1"}],"next":"page2"}`))
	})

	const creds = `{"apiKey":"vitally-secret","region":"eu"}`
	out, err := vitallyExecute(executor, "vitally.list_accounts", map[string]any{"limit": float64(2)}, creds)
	if err != nil {
		t.Fatalf("list_accounts: %v", err)
	}
	if gotPath != "/resources/accounts" || gotAuth != providers.RESTBasicAuth("vitally-secret", ":") || !strings.Contains(gotQuery, "limit=2") {
		t.Fatalf("request = %s %s %s", gotMethod, gotPath, gotQuery)
	}
	accounts := out.(map[string]any)["accounts"].([]any)
	if len(accounts) != 1 || out.(map[string]any)["next"] != "page2" {
		t.Fatalf("out = %#v", out)
	}

	out, err = vitallyExecute(executor, "vitally.create_account", map[string]any{"externalId": "u1", "name": "Acme"}, creds)
	if err != nil {
		t.Fatalf("create_account: %v", err)
	}
	if gotMethod != http.MethodPost || !strings.Contains(gotBody, `"externalId":"u1"`) {
		t.Fatalf("request = %s %s", gotMethod, gotBody)
	}
	if out.(map[string]any)["account"] == nil {
		t.Fatalf("out = %#v", out)
	}

	out, err = vitallyExecute(executor, "vitally.delete_account", map[string]any{"id": "acc-1"}, creds)
	if err != nil {
		t.Fatalf("delete_account: %v", err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/resources/accounts/acc-1" || out.(map[string]any)["deleted"] != true {
		t.Fatalf("request = %s %s out=%#v", gotMethod, gotPath, out)
	}

	for _, tc := range []struct {
		action               string
		input                map[string]any
		wantMethod, wantPath string
	}{
		{"vitally.get_account", map[string]any{"id": "acc-1"}, http.MethodGet, "/resources/accounts/acc-1"},
		{"vitally.update_account", map[string]any{"id": "acc-1", "name": "New"}, http.MethodPut, "/resources/accounts/acc-1"},
	} {
		if _, err := vitallyExecute(executor, tc.action, tc.input, creds); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethod != tc.wantMethod || gotPath != tc.wantPath {
			t.Fatalf("%s = %s %s", tc.action, gotMethod, gotPath)
		}
	}
}

func TestVitallyValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newVitallyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad vitally-secret"}`))
	})

	const creds = `{"apiKey":"vitally-secret","region":"eu"}`
	_, err := vitallyExecute(executor, "vitally.create_account", map[string]any{"externalId": "u1"}, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = vitallyExecute(executor, "vitally.get_account", nil, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = vitallyExecute(executor, "vitally.get_account", map[string]any{"id": "1"}, `{"apiKey":"vitally-secret"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = vitallyExecute(executor, "vitally.list_accounts", nil, creds)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "vitally-secret") {
		t.Fatalf("credential leaked in %v", err)
	}
}
