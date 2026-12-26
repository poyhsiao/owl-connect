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

func TestKeygenExecutorResourcesAndActions(t *testing.T) {
	t.Parallel()
	const key = "keygen-secret-123"
	var requests []string
	status := http.StatusOK
	body := `{"data":{"id":"lic-1","type":"licenses","attributes":{"name":"Pro"}}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("authorization")+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKeygenExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `","account":"acct-9"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keygen.whoami", Credentials: credentials})
	if err != nil {
		t.Fatalf("whoami: %v", err)
	}
	if record := out.(map[string]any); record["data"] == nil {
		t.Fatalf("out = %#v", out)
	}
	if requests[0] != "GET /acct-9/me Bearer "+key+" " {
		t.Fatalf("whoami request = %q", requests[0])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.list_licenses", Credentials: credentials,
		Input: map[string]any{"pageNumber": float64(2), "pageSize": float64(25), "filter": map[string]any{"status": "active"}},
	}); err != nil {
		t.Fatalf("list_licenses: %v", err)
	}
	if !strings.Contains(requests[1], "page%5Bnumber%5D=2") || !strings.Contains(requests[1], "filter%5Bstatus%5D=active") {
		t.Fatalf("list_licenses request = %q", requests[1])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.create_license", Credentials: credentials,
		Input: map[string]any{"attributes": map[string]any{"name": "Pro"}},
	}); err != nil {
		t.Fatalf("create_license: %v", err)
	}
	if !strings.Contains(requests[2], `POST /acct-9/licenses Bearer `+key+` {"data":{"attributes":{"name":"Pro"},"type":"licenses"}}`) {
		t.Fatalf("create_license request = %q", requests[2])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.update_license", Credentials: credentials,
		Input: map[string]any{"id": "lic-1", "attributes": map[string]any{"name": "Enterprise"}},
	}); err != nil {
		t.Fatalf("update_license: %v", err)
	}
	if !strings.Contains(requests[3], "PATCH /acct-9/licenses/lic-1") {
		t.Fatalf("update_license request = %q", requests[3])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.suspend_license", Credentials: credentials, Input: map[string]any{"id": "lic-1"},
	}); err != nil {
		t.Fatalf("suspend_license: %v", err)
	}
	if !strings.Contains(requests[4], "POST /acct-9/licenses/lic-1/actions/suspend") {
		t.Fatalf("suspend_license request = %q", requests[4])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.revoke_license", Credentials: credentials, Input: map[string]any{"id": "lic-1"},
	}); err != nil {
		t.Fatalf("revoke_license: %v", err)
	}
	if !strings.Contains(requests[5], "DELETE /acct-9/licenses/lic-1/actions/revoke") {
		t.Fatalf("revoke_license request = %q", requests[5])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.attach_license_users", Credentials: credentials,
		Input: map[string]any{"id": "lic-1", "userIds": []any{"u1", "u2"}},
	}); err != nil {
		t.Fatalf("attach_license_users: %v", err)
	}
	if !strings.Contains(requests[6], `"data":[{"id":"u1","type":"users"},{"id":"u2","type":"users"}]`) {
		t.Fatalf("attach_license_users request = %q", requests[6])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.change_license_policy", Credentials: credentials,
		Input: map[string]any{"id": "lic-1", "policyId": "pol-1"},
	}); err != nil {
		t.Fatalf("change_license_policy: %v", err)
	}
	if !strings.Contains(requests[7], "PUT /acct-9/licenses/lic-1/policy") || !strings.Contains(requests[7], `"type":"policies"`) {
		t.Fatalf("change_license_policy request = %q", requests[7])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.validate_license_key", Credentials: credentials,
		Input: map[string]any{"key": "LICENSE-KEY", "nonce": float64(1)},
	}); err != nil {
		t.Fatalf("validate_license_key: %v", err)
	}
	if !strings.Contains(requests[8], "POST /acct-9/licenses/actions/validate-key ") || requests[8] == "" {
		t.Fatalf("validate_license_key request = %q", requests[8])
	}
	if strings.Contains(requests[8], "Bearer "+key) {
		t.Fatalf("validate_license_key must not send account auth: %q", requests[8])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.delete_component", Credentials: credentials, Input: map[string]any{"id": "c1"},
	}); err != nil {
		t.Fatalf("delete_component: %v", err)
	}
	if !strings.Contains(requests[9], "DELETE /acct-9/components/c1") {
		t.Fatalf("delete_component request = %q", requests[9])
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "keygen.retrieve_license", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keygen.whoami", Credentials: `{"apiKey":"` + key + `"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keygen.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"errors":[{"detail":"slow down"}]}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keygen.whoami", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"errors":[{"detail":"bad `+key+`"}]}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keygen.whoami", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
