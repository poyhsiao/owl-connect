package security

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestOktaActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastMethod, lastPath, lastQuery, lastAuth string
	var lastBody map[string]any
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.Path, r.URL.RawQuery
		lastAuth = r.Header.Get("authorization")
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &lastBody)
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"errorSummary":"denied"}`)
			return
		}
		switch {
		case r.URL.Path == "/api/v1/users" && r.Method == http.MethodGet:
			w.Header().Set("link", `<https://example.okta.com/api/v1/users?after=abc>; rel="next"`)
			_, _ = io.WriteString(w, `[{"id":"u1","status":"ACTIVE","profile":{"email":"a@example.com"}}]`)
		case r.URL.Path == "/api/v1/users" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"u2","status":"STAGED","profile":{"email":"b@example.com"}}`)
		case r.URL.Path == "/api/v1/users/u1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"u1","status":"DEPROVISIONED"}`)
		case r.URL.Path == "/api/v1/users/u1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/v1/users/u1/lifecycle/activate":
			_, _ = io.WriteString(w, `{}`)
		case r.URL.Path == "/api/v1/groups" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id":"g1","profile":{"name":"Group"}}]`)
		case r.URL.Path == "/api/v1/groups/g1/users/u1":
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/v1/users/me":
			_, _ = io.WriteString(w, `{"id":"u1","status":"ACTIVE","profile":{"email":"a@example.com"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &oktaExecutor{client: server.Client()}
	credentials := `{"orgUrl":"` + server.URL + `","apiToken":"token"}`
	ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "okta.list_users", Input: map[string]any{"search": "acme"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/api/v1/users" || lastQuery != "limit=200&search=acme&sortOrder=asc" {
		t.Fatalf("request = %s %s?%s", lastMethod, lastPath, lastQuery)
	}
	if lastAuth != "SSWS token" {
		t.Fatalf("authorization = %q", lastAuth)
	}
	if out.(map[string]any)["nextAfter"] != "abc" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "okta.create_user",
		Input:       map[string]any{"profile": map[string]any{"email": "b@example.com"}, "groupIds": []any{"g1"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}
	if lastQuery != "activate=true&provider=false" {
		t.Fatalf("query = %q", lastQuery)
	}
	if groups := lastBody["groupIds"].([]any); len(groups) != 1 || groups[0] != "g1" {
		t.Fatalf("body = %#v", lastBody)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "okta.update_user", Input: map[string]any{"userId": "u1"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "okta.delete_user", Input: map[string]any{"userId": "u1"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("delete user: %v", err)
	}
	if out.(map[string]any)["result"] != "deleted" || out.(map[string]any)["deleted"] != true {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "okta.lifecycle_user", Input: map[string]any{"userId": "u1", "operation": "activate", "sendEmail": true}, Credentials: credentials}); err != nil {
		t.Fatalf("lifecycle: %v", err)
	}
	if lastQuery != "sendEmail=true" {
		t.Fatalf("query = %q", lastQuery)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "okta.lifecycle_user", Input: map[string]any{"userId": "u1", "operation": "nope"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "okta.add_user_to_group", Input: map[string]any{"groupId": "g1", "userId": "u1"}, Credentials: credentials}); err != nil {
		t.Fatalf("add to group: %v", err)
	}

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "okta.list_groups", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestOktaIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"errorSummary":"denied"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"u1","profile":{"email":"a@example.com"}}`)
	}))
	t.Cleanup(server.Close)
	executor := &oktaExecutor{client: server.Client()}
	credentials := `{"orgUrl":"` + server.URL + `","apiToken":"token"}`
	ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})

	identity, err := executor.QueryIdentity(ctx, credentials)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if identity != "okta:"+server.Listener.Addr().String()+":u1" {
		t.Fatalf("identity = %q", identity)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(ctx, credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
