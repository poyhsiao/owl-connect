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

func TestKnowbe4ExecutorReporting(t *testing.T) {
	t.Parallel()
	const key = "knowbe4-secret-456"
	var requests []string
	status := http.StatusOK
	body := `{"id":10,"name":"Acme","domains":["acme.com"],"number_of_seats":50}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("authorization"))
		w.Header().Set("x-next-cursor", "next-1")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKnowbe4Executor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knowbe4.get_account", Credentials: credentials})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if record := out.(map[string]any); record["account"].(map[string]any)["domains"].([]any)[0] != "acme.com" {
		t.Fatalf("out = %#v", out)
	}
	if requests[0] != "GET /v1/account Bearer "+key {
		t.Fatalf("account request = %q", requests[0])
	}

	body = `[{"id":1,"email":"a@b.c","first_name":"A","groups":[2]}]`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "knowbe4.list_users",
		Credentials: credentials,
		Input:       map[string]any{"status": "active", "perPage": float64(10), "expandGroups": true},
	})
	if err != nil {
		t.Fatalf("list_users: %v", err)
	}
	record := out.(map[string]any)
	if len(record["users"].([]any)) != 1 || record["pagination"].(map[string]any)["nextCursor"] != "next-1" {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[1], "expand=group") || !strings.Contains(requests[1], "per_page=10") {
		t.Fatalf("list_users request = %q", requests[1])
	}

	body = `{"id":1,"email":"a@b.c"}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "knowbe4.get_user", Credentials: credentials, Input: map[string]any{"userId": float64(1)},
	}); err != nil {
		t.Fatalf("get_user: %v", err)
	}
	if !strings.Contains(requests[2], "/v1/users/1") {
		t.Fatalf("get_user request = %q", requests[2])
	}

	body = `[{"id":2,"name":"Engineering"}]`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knowbe4.list_groups", Credentials: credentials}); err != nil {
		t.Fatalf("list_groups: %v", err)
	}
	body = `{"id":2,"name":"Engineering"}`
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "knowbe4.get_group", Credentials: credentials, Input: map[string]any{"groupId": float64(2)},
	}); err != nil {
		t.Fatalf("get_group: %v", err)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "knowbe4.get_user", Credentials: credentials, Input: map[string]any{"userId": float64(0)},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knowbe4.get_account", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knowbe4.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knowbe4.get_account", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "knowbe4.get_account", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
