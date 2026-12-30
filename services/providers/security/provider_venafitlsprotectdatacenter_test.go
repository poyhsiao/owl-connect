package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const venafiTestCredential = `{"domain":"https://venafi.example.com","clientId":"client-1","username":"admin","password":"venafi-secret"}`

func newVenafiDatacenterTestExecutor(t *testing.T, handler http.HandlerFunc) *venafiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &venafiExecutor{
		client:  server.Client(),
		baseURL: server.URL,
	}
}

func venafiTestContext() context.Context {
	return contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})
}

func TestVenafiActions(t *testing.T) {
	t.Parallel()

	executor := newVenafiDatacenterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/vedauth/authorize/oauth":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["client_id"] != "client-1" || body["scope"] != "certificate:manage" {
				t.Errorf("auth body = %v", body)
			}
			_, _ = w.Write([]byte(`{"access_token":"venafi-token"}`))
		case r.URL.EscapedPath() == "/vedsdk/Certificates/cert%2F1":
			if r.Header.Get("authorization") != "Bearer venafi-token" {
				t.Errorf("authorization = %s", r.Header.Get("authorization"))
			}
			_, _ = w.Write([]byte(`{"CN":"example.com"}`))
		case r.URL.Path == "/vedsdk/Certificates/CheckPolicy":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["PolicyDN"] != `\VED\Policy` {
				t.Errorf("check policy body = %v", body)
			}
			_, _ = w.Write([]byte(`{"PolicyDN":"\\VED\\Policy"}`))
		case r.URL.Path == "/vedsdk/Certificates":
			if r.URL.Query().Get("Limit") != "5" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`{"Certificates":[{"CN":"a.example.com"}],"_links":[{"Next":"https://venafi.example.com/vedsdk/Certificates?Limit=5"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := venafiTestContext()
	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "venafitlsprotectdatacenter.get_certificate", Credentials: venafiTestCredential,
		Input: map[string]any{"certificateId": "cert/1"},
	})
	if err != nil || out.(map[string]any)["certificate"].(map[string]any)["CN"] != "example.com" {
		t.Fatalf("get_certificate = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "venafitlsprotectdatacenter.list_certificates", Credentials: venafiTestCredential,
		Input: map[string]any{"limit": 5},
	})
	if err != nil {
		t.Fatalf("list_certificates: %v", err)
	}
	result := out.(map[string]any)
	if len(result["certificates"].([]any)) != 1 || result["next"] != "https://venafi.example.com/vedsdk/Certificates?Limit=5" {
		t.Fatalf("list = %#v", result)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "venafitlsprotectdatacenter.check_policy", Credentials: venafiTestCredential,
		Input: map[string]any{"policyDn": `\VED\Policy`},
	})
	if err != nil || out.(map[string]any)["policy"].(map[string]any)["PolicyDN"] != `\VED\Policy` {
		t.Fatalf("check_policy = %#v, %v", out, err)
	}
}

func TestVenafiErrors(t *testing.T) {
	t.Parallel()

	executor := newVenafiDatacenterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad password venafi-secret"}`))
	})
	ctx := venafiTestContext()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "venafitlsprotectdatacenter.get_certificate", Credentials: venafiTestCredential,
		Input: map[string]any{"certificateId": "cert/1"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "venafi-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "venafitlsprotectdatacenter.get_certificate", Credentials: `{"domain":"http://venafi.example.com","clientId":"c","username":"u","password":"p"}`,
		Input: map[string]any{"certificateId": "cert/1"},
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "venafitlsprotectdatacenter.get_certificate", Credentials: venafiTestCredential,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", 422)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "venafitlsprotectdatacenter.unknown", Credentials: venafiTestCredential})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
