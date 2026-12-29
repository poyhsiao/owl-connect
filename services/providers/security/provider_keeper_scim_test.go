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

func TestKeeperScimExecutorActions(t *testing.T) {
	t.Parallel()
	const key = "keeper-secret-789"
	var paths []string
	status := http.StatusOK
	body := `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"Resources":[{"id":"u1"}],"totalResults":1,"startIndex":1,"itemsPerPage":1}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("authorization"))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKeeperScimExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `","nodeId":"n1","region":"us"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keeper_scim.get_service_provider_config", Credentials: credentials})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if record := out.(map[string]any); record["config"] == nil {
		t.Fatalf("out = %#v", out)
	}
	if paths[0] != "GET /n1/ServiceProviderConfig Bearer "+key {
		t.Fatalf("config path = %q", paths[0])
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keeper_scim.list_users",
		Credentials: credentials,
		Input:       map[string]any{"startIndex": float64(2), "count": float64(10), "filter": `userName eq "a"`},
	})
	if err != nil {
		t.Fatalf("list_users: %v", err)
	}
	if record := out.(map[string]any); record["totalResults"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(paths[1], "startIndex=2") || !strings.Contains(paths[1], "filter=") {
		t.Fatalf("list_users path = %q", paths[1])
	}

	body = `{"id":"u1","userName":"alice"}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keeper_scim.get_user",
		Credentials: credentials,
		Input:       map[string]any{"id": "u1"},
	})
	if err != nil {
		t.Fatalf("get_user: %v", err)
	}
	if record := out.(map[string]any); record["user"].(map[string]any)["userName"] != "alice" {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(paths[2], "/Users/u1") {
		t.Fatalf("get_user path = %q", paths[2])
	}

	body = `{"Resources":[{"id":"g1"}],"totalResults":1}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keeper_scim.list_groups",
		Credentials: credentials,
		Input:       map[string]any{"excludedAttributes": []any{"members"}},
	}); err != nil {
		t.Fatalf("list_groups: %v", err)
	}
	if !strings.Contains(paths[3], "excludedAttributes=members") {
		t.Fatalf("list_groups path = %q", paths[3])
	}
	body = `{"id":"g1","displayName":"Admins"}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keeper_scim.get_group",
		Credentials: credentials,
		Input:       map[string]any{"id": "g1"},
	}); err != nil {
		t.Fatalf("get_group: %v", err)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keeper_scim.get_user",
		Credentials: credentials,
		Input:       map[string]any{"id": ".."},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keeper_scim.list_users", Credentials: `{"apiKey":"` + key + `"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keeper_scim.missing", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"detail":"rate limited"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keeper_scim.get_service_provider_config", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"detail":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keeper_scim.get_service_provider_config", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
