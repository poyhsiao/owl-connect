package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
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

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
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

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "sage_sales_management.get_accounts_schema", Input: map[string]any{}, Credentials: credentials}); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if lastPath != "/accounts/schema" {
		t.Fatalf("path = %q", lastPath)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "sage_sales_management.get_account", Input: map[string]any{"id": float64(5)}, Credentials: credentials}); err != nil {
		t.Fatalf("get: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "sage_sales_management.create_account", Input: map[string]any{"data": map[string]any{"name": "Acme"}}, Credentials: credentials}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if lastBody["name"] != "Acme" {
		t.Fatalf("body = %#v", lastBody)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "sage_sales_management.update_account", Input: map[string]any{"id": float64(5), "data": map[string]any{"name": "Acme2"}}, Credentials: credentials}); err != nil {
		t.Fatalf("update: %v", err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "sage_sales_management.delete_account", Input: map[string]any{"id": float64(5)}, Credentials: credentials})
	if err != nil || out.(map[string]any)["status"] != http.StatusNoContent {
		t.Fatalf("delete = %#v, %v", out, err)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "sage_sales_management.get_account", Input: map[string]any{"id": "abc"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status = http.StatusUnauthorized
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "sage_sales_management.list_accounts", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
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
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sage_sales_management.list_accounts", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

type sageSalesRequest struct {
	method, path, query, session, count, extra, contentType string
	body                                                    map[string]any
}

func TestSageSalesManagementContactAndOpportunityActions(t *testing.T) {
	t.Parallel()
	var last sageSalesRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last = sageSalesRequest{
			method: r.Method, path: r.URL.Path, query: r.URL.RawQuery,
			session: r.Header.Get("x-session-key"), count: r.Header.Get("count"),
			extra:       r.Header.Get("extrafielddescription"),
			contentType: r.Header.Get("content-type"),
		}
		raw, _ := io.ReadAll(r.Body)
		last.body = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &last.body)
		}
		if r.URL.Path == "/login" {
			_, _ = io.WriteString(w, `{"token":"session"}`)
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
		resource, record := parts[0], strings.TrimSuffix(parts[0], "s")
		if strings.HasSuffix(resource, "ies") {
			record = strings.TrimSuffix(resource, "ies") + "y"
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/schema"):
			_, _ = io.WriteString(w, `{"fields":[{"name":"name"}]}`)
		case r.Method == http.MethodGet && len(parts) == 1:
			_, _ = io.WriteString(w, `{"`+resource+`":[{"id":1},{"id":2}]}`)
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"`+record+`":{"id":5}}`)
		case r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"`+record+`":{"id":6}}`)
		case r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"`+record+`":{"id":5,"updated":true}}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &sageSalesManagementExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"publicApiKey":"public","privateApiKey":"private"}`
	ctx := context.Background()

	for _, family := range []struct{ resource, record string }{
		{"contacts", "contact"},
		{"opportunities", "opportunity"},
	} {
		family := family
		t.Run(family.resource, func(t *testing.T) {
			run := func(t *testing.T, action string, input map[string]any) any {
				t.Helper()
				out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "sage_sales_management." + action, Input: input, Credentials: credentials})
				if err != nil {
					t.Fatalf("%s: %v", action, err)
				}
				return out
			}
			assertRequest := func(t *testing.T, method, path, query string, headers map[string]string, body map[string]any) {
				t.Helper()
				if last.method != method || last.path != path || last.query != query {
					t.Fatalf("request = %s %s?%s", last.method, last.path, last.query)
				}
				if last.session != "session" {
					t.Fatalf("session = %q", last.session)
				}
				for name, want := range headers {
					got := map[string]string{"count": last.count, "extrafielddescription": last.extra}[name]
					if got != want {
						t.Fatalf("header %s = %q, want %q", name, got, want)
					}
				}
				if body != nil && last.contentType != "application/json" {
					t.Fatalf("content-type = %q for body %#v on %s %s", last.contentType, last.body, last.method, last.path)
				}
				if !reflect.DeepEqual(last.body, body) {
					t.Fatalf("body = %#v, want %#v", last.body, body)
				}
			}

			out := run(t, "get_"+family.record+"s_schema", map[string]any{})
			assertRequest(t, http.MethodGet, "/"+family.resource+"/schema", "", nil, nil)
			if out.(map[string]any)["schema"].(map[string]any)["fields"] == nil || out.(map[string]any)["raw"] == nil {
				t.Fatalf("schema = %#v", out)
			}

			out = run(t, "list_"+family.resource, map[string]any{
				"page": float64(2), "count": float64(10), "where": "name='Acme'",
				"order": "id desc", "lang": "en", "extraFieldDescription": true,
			})
			assertRequest(t, http.MethodGet, "/"+family.resource, "lang=en&order=id+desc&page=2&where=name%3D%27Acme%27",
				map[string]string{"count": "10", "extrafielddescription": "1"}, nil)
			if items := out.(map[string]any)[family.resource].([]any); len(items) != 2 {
				t.Fatalf("%s = %#v", family.resource, items)
			}

			out = run(t, "get_"+family.record, map[string]any{"id": float64(5)})
			assertRequest(t, http.MethodGet, "/"+family.resource+"/5", "", nil, nil)
			if out.(map[string]any)[family.record].(map[string]any)["id"] != float64(5) {
				t.Fatalf("%s = %#v", family.record, out)
			}

			out = run(t, "create_"+family.record, map[string]any{"data": map[string]any{"name": "Acme"}})
			assertRequest(t, http.MethodPost, "/"+family.resource, "", nil, map[string]any{"name": "Acme"})
			if out.(map[string]any)[family.record].(map[string]any)["id"] != float64(6) {
				t.Fatalf("created = %#v", out)
			}

			out = run(t, "update_"+family.record, map[string]any{"id": float64(5), "data": map[string]any{"name": "Acme2"}})
			assertRequest(t, http.MethodPut, "/"+family.resource+"/5", "", nil, map[string]any{"name": "Acme2"})
			if out.(map[string]any)[family.record].(map[string]any)["updated"] != true {
				t.Fatalf("updated = %#v", out)
			}

			out = run(t, "delete_"+family.record, map[string]any{"id": float64(5)})
			assertRequest(t, http.MethodDelete, "/"+family.resource+"/5", "", nil, nil)
			if deleted := out.(map[string]any); deleted["ok"] != true || deleted["status"] != http.StatusNoContent {
				t.Fatalf("delete = %#v", deleted)
			}
		})
	}
}
