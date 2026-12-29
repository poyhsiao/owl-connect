package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const juniperMistTestCredentials = `{"apiKey":"secret"}`

func newJuniperMistTestExecutor(t *testing.T, handler http.HandlerFunc) *JuniperMistExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &JuniperMistExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJuniperMistActions(t *testing.T) {
	t.Parallel()

	executor := newJuniperMistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Token secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/self":
			_, _ = w.Write([]byte(`{"admin_id":"a1","email":"ada@example.test","first_name":"Ada","last_name":"Lovelace","privileges":[{"org":{"id":"o1","name":"Org"},"site":{"id":"s1","name":"Site"}}]}`))
		case "/orgs/o1/sites":
			if r.URL.Query().Get("limit") != "5" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"id":"s1","name":"Site","org_id":"o1"}]`))
		case "/sites/s1/devices":
			_, _ = w.Write([]byte(`[{"id":"d1","name":"AP","mac":"00:11"}]`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "juniper_mist.get_self", Credentials: juniperMistTestCredentials,
	})
	if err != nil || out.(map[string]any)["self"].(map[string]any)["name"] != "Ada Lovelace" {
		t.Fatalf("get_self = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "juniper_mist.list_org_sites", Credentials: juniperMistTestCredentials,
		Input: map[string]any{"orgId": "o1", "limit": 5},
	})
	if err != nil || len(out.(map[string]any)["sites"].([]any)) != 1 {
		t.Fatalf("list_org_sites = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "juniper_mist.list_site_devices", Credentials: juniperMistTestCredentials,
		Input: map[string]any{"siteId": "s1"},
	})
	if err != nil || len(out.(map[string]any)["devices"].([]any)) != 1 {
		t.Fatalf("list_site_devices = %#v, %v", out, err)
	}
}

func TestJuniperMistValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJuniperMistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"token secret denied"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "juniper_mist.list_org_sites", Credentials: juniperMistTestCredentials},
		{ActionID: "juniper_mist.list_site_devices", Credentials: juniperMistTestCredentials, Input: map[string]any{"siteId": "a/b"}},
		{ActionID: "juniper_mist.get_self", Credentials: `{"apiKey":"secret","apiBaseUrl":"https://evil.test/api/v1"}`},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "juniper_mist.get_self", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "juniper_mist.get_self", Credentials: juniperMistTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "juniper_mist.unknown", Credentials: juniperMistTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
