package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKintoneExecutorDirectory(t *testing.T) {
	t.Parallel()
	const key = "kintone-secret-123"
	var paths []string
	status := http.StatusOK
	body := `{"users":[{"id":"1","code":"alice","name":"Alice","email":"a@b.c","valid":true}]}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("authorization"))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKintoneExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `","subdomain":"acme"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kintone.list_users",
		Credentials: credentials,
		Input:       map[string]any{"codes": []any{"alice"}, "offset": float64(0), "size": float64(10)},
	})
	if err != nil {
		t.Fatalf("list_users: %v", err)
	}
	record := out.(map[string]any)
	if users := record["users"].([]any); len(users) != 1 || users[0].(map[string]any)["code"] != "alice" {
		t.Fatalf("out = %#v", out)
	}
	if paths[0] != "GET /v1/users.json?codes%5B0%5D=alice&offset=0&size=10 Bearer "+key {
		t.Fatalf("list_users path = %q", paths[0])
	}

	body = `{"organizations":[{"id":"2","code":"eng","name":"Engineering"}]}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kintone.list_departments",
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_departments: %v", err)
	}
	if record := out.(map[string]any); len(record["departments"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	body = `{"groups":[{"id":"3","code":"admins","name":"Admins"}]}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kintone.list_groups", Credentials: credentials})
	if err != nil {
		t.Fatalf("list_groups: %v", err)
	}
	if record := out.(map[string]any); len(record["groups"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	body = `{"organizationTitles":[{"organization":{"id":"2","code":"eng"},"title":{"id":"5","name":"Lead"}}]}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kintone.get_user_departments",
		Credentials: credentials,
		Input:       map[string]any{"code": "alice"},
	})
	if err != nil {
		t.Fatalf("get_user_departments: %v", err)
	}
	if record := out.(map[string]any); len(record["organizationTitles"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(paths[len(paths)-1], "/v1/user/organizations.json?code=alice") {
		t.Fatalf("path = %q", paths[len(paths)-1])
	}

	body = `{"groups":[{"id":"3","code":"admins"}]}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kintone.get_user_groups",
		Credentials: credentials,
		Input:       map[string]any{"code": "alice"},
	}); err != nil {
		t.Fatalf("get_user_groups: %v", err)
	}

	body = `{"users":[{"code":"alice","services":["kintone"]}]}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kintone.get_user_services",
		Credentials: credentials,
		Input:       map[string]any{"codes": []any{"alice"}, "size": float64(10)},
	})
	if err != nil {
		t.Fatalf("get_user_services: %v", err)
	}
	if record := out.(map[string]any); len(record["users"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kintone.list_users",
		Credentials: credentials,
		Input:       map[string]any{"ids": []any{1}, "codes": []any{"alice"}},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "kintone.list_users",
		Credentials: credentials,
		Input:       map[string]any{"size": float64(200)},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kintone.list_users", Credentials: `{"apiKey":"` + key + `"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kintone.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kintone.list_users", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kintone.list_users", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
