package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSageSalesManagementActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastMethod, lastPath, lastQuery, lastSession, lastCount, lastExtra string
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.Path, r.URL.RawQuery
		lastSession = r.Header.Get("x-session-key")
		lastCount = r.Header.Get("count")
		lastExtra = r.Header.Get("extrafielddescription")
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &lastBody)
		}
		if r.URL.Path == "/login" {
			if lastBody["username"] != "public" || lastBody["password"] != "private" {
				t.Errorf("login body = %#v", lastBody)
			}
			_, _ = io.WriteString(w, `{"token":"session"}`)
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		switch {
		case r.URL.Path == "/users":
			_, _ = io.WriteString(w, `[{"id":9,"email":"a@example.com"}]`)
		case r.URL.Path == "/accounts/schema":
			_, _ = io.WriteString(w, `{"fields":[{"name":"name"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/accounts":
			_, _ = io.WriteString(w, `{"accounts":[{"id":1},{"id":2}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/5":
			_, _ = io.WriteString(w, `{"account":{"id":5}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/accounts":
			_, _ = io.WriteString(w, `{"account":{"id":6}}`)
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/5":
			_, _ = io.WriteString(w, `{"account":{"id":5}}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/accounts/5":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &sageSalesManagementExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"publicApiKey":"public","privateApiKey":"private"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{
		ActionID: "sage_sales_management.list_accounts",
		Input: map[string]any{
			"page": float64(2), "where": "name='Acme'", "count": float64(10),
			"extraFieldDescription": true,
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/accounts" || lastQuery != "page=2&where=name%3D%27Acme%27" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}
	if lastSession != "session" || lastCount != "10" || lastExtra != "1" {
		t.Fatalf("headers session=%q count=%q extra=%q", lastSession, lastCount, lastExtra)
	}
	accounts := out.(map[string]any)["accounts"].([]any)
	if len(accounts) != 2 {
		t.Fatalf("accounts = %#v", accounts)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "sage_sales_management.get_accounts_schema", Input: map[string]any{}, Credentials: credentials}); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if lastPath != "/accounts/schema" {
		t.Fatalf("path = %q", lastPath)
	}
	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "sage_sales_management.get_account", Input: map[string]any{"id": float64(5)}, Credentials: credentials}); err != nil {
		t.Fatalf("get: %v", err)
	}
	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "sage_sales_management.create_account", Input: map[string]any{"data": map[string]any{"name": "Acme"}}, Credentials: credentials}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if lastBody["name"] != "Acme" {
		t.Fatalf("body = %#v", lastBody)
	}
	if _, err := executor.Execute(ctx, ExecuteRequest{ActionID: "sage_sales_management.update_account", Input: map[string]any{"id": float64(5), "data": map[string]any{"name": "Acme2"}}, Credentials: credentials}); err != nil {
		t.Fatalf("update: %v", err)
	}
	out, err = executor.Execute(ctx, ExecuteRequest{ActionID: "sage_sales_management.delete_account", Input: map[string]any{"id": float64(5)}, Credentials: credentials})
	if err != nil || out.(map[string]any)["status"] != http.StatusNoContent {
		t.Fatalf("delete = %#v, %v", out, err)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "sage_sales_management.get_account", Input: map[string]any{"id": "abc"}, Credentials: credentials})
	assertRuntimeCode(t, err, "invalid_input")

	status = http.StatusUnauthorized
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "sage_sales_management.list_accounts", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "provider_error")
}

func TestSageSalesManagementIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" && status == http.StatusOK {
			_, _ = io.WriteString(w, `{"token":"session"}`)
			return
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"denied"}`)
	}))
	t.Cleanup(server.Close)
	executor := &sageSalesManagementExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"publicApiKey":"public","privateApiKey":"private"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "sage-sales-management-account" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	assertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), ExecuteRequest{ActionID: "sage_sales_management.list_accounts", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "rate_limited")
}
