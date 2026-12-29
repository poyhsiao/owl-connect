package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zerotierV2Credential = `{"apiVersion":"v2","apiKey":"zt-secret","orgId":"org-1"}`
const zerotierV1Credential = `{"apiVersion":"v1","apiKey":"zt-v1-secret"}`

func newZerotierTestExecutor(t *testing.T, handler http.HandlerFunc) *zerotierExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &zerotierExecutor{
		client: server.Client(), baseV1: server.URL + "/api/v1",
		baseV2: server.URL + "/api/v2", baseV2B: server.URL + "/api/v2beta",
	}
}

func TestZerotierActions(t *testing.T) {
	t.Parallel()

	executor := newZerotierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("authorization"); auth != "Bearer zt-secret" && auth != "token zt-v1-secret" {
			t.Errorf("authorization = %q", auth)
		}
		var body any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/network":
			if r.URL.Query().Get("org-id") != "org-1" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"8056c2e21c000001"}],"stats":{"total":1}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/network-group/grp-1/network":
			_, _ = w.Write([]byte(`{"id":"8056c2e21c000001"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/network/8056c2e21c000001/member/abc123def0":
			_, _ = w.Write([]byte(`{"deviceId":"abc123def0","authorized":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/network/8056c2e21c000001/member/authorize":
			_, _ = w.Write([]byte(`{"authorized":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/org/org-1/webhook":
			record, _ := body.(map[string]any)
			if record["url"] != "https://example.com/hook" {
				t.Errorf("webhook body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"id":"wh-1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/network/8056c2e21c000001/member/authorize" && r.Header.Get("authorization") == "Bearer zt-secret":
			_, _ = w.Write([]byte(`{"authorized":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/status":
			_, _ = w.Write([]byte(`{"version":"1.0"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2beta/network/8056c2e21c000001/flow-rule":
			_, _ = w.Write([]byte(`{"kind":"ALLOW"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zerotier.list_networks", Credentials: zerotierV2Credential,
	})
	if err != nil || len(out.(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("list_networks = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zerotier.create_network", Credentials: zerotierV2Credential,
		Input: map[string]any{"networkGroupId": "grp-1", "name": "Lab"},
	})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["id"] != "8056c2e21c000001" {
		t.Fatalf("create_network = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zerotier.get_member", Credentials: zerotierV2Credential,
		Input: map[string]any{"networkId": "8056c2e21c000001", "memberId": "abc123def0"},
	})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["authorized"] != true {
		t.Fatalf("get_member = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zerotier.authorize_members", Credentials: zerotierV2Credential,
		Input: map[string]any{"networkId": "8056c2e21c000001", "deviceIds": []any{"abc123def0"}},
	})
	if err != nil || out.(map[string]any)["ok"] != true {
		t.Fatalf("authorize_members = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zerotier.create_webhook", Credentials: zerotierV2Credential,
		Input: map[string]any{"orgId": "org-1", "url": "https://example.com/hook", "eventList": []any{"network.created"}},
	})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["id"] != "wh-1" {
		t.Fatalf("create_webhook = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zerotier.get_status", Credentials: zerotierV1Credential,
	})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["version"] != "1.0" {
		t.Fatalf("get_status = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zerotier.get_flow_rules", Credentials: zerotierV2Credential,
		Input: map[string]any{"networkId": "8056c2e21c000001"},
	})
	if err != nil || out.(map[string]any)["result"].(map[string]any)["kind"] != "ALLOW" {
		t.Fatalf("get_flow_rules = %#v, %v", out, err)
	}
}

func TestZerotierErrors(t *testing.T) {
	t.Parallel()

	executor := newZerotierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid zt-secret token"}`))
	})
	for _, credential := range []string{``, `not-json`, `{}`, `{"apiVersion":"v3","apiKey":"k"}`, `{"apiVersion":"v2"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "zerotier.list_networks", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zerotier.get_status", Credentials: zerotierV2Credential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zerotier.list_networks", Credentials: zerotierV2Credential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if strings.Contains(err.Error(), "zt-secret") {
		t.Fatalf("credential leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zerotier.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
