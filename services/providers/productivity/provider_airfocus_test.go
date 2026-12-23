package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const airfocusTestCredentials = `{"apiKey":"pat"}`

func airfocusTestExecutor(t *testing.T, handler http.HandlerFunc) *airfocusExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &airfocusExecutor{client: server.Client(), baseURL: server.URL}
}

func airfocusExecute(executor *airfocusExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAirfocusRequests(t *testing.T) {
	t.Parallel()
	var method, path, authorization string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization = r.Method, r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		switch {
		case r.URL.Path == "/profile":
			_, _ = io.WriteString(w, `{"email":"ada@example.com","fullName":"Ada"}`)
		case r.URL.Path == "/workspaces/search":
			_, _ = io.WriteString(w, `{"items":[{"id":"w"},1],"totalItems":7}`)
		case r.Method == http.MethodPost && r.URL.Path == "/workspaces/w1/items":
			_, _ = io.WriteString(w, `{"id":"new"}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = io.WriteString(w, `{"id":"one"}`)
		}
	})
	executor := &airfocusExecutor{client: server.Client(), baseURL: server.URL}

	out, err := airfocusExecute(executor, "airfocus.get_profile", map[string]any{}, airfocusTestCredentials)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if method != http.MethodGet || path != "/profile" || authorization != "Bearer pat" || out.(map[string]any)["profile"].(map[string]any)["email"] != "ada@example.com" {
		t.Fatalf("request = %s %s auth=%s out=%#v", method, path, authorization, out)
	}

	out, err = airfocusExecute(executor, "airfocus.search_workspaces", map[string]any{"archived": true, "filter": map[string]any{"field": "x"}, "bogus": 1}, airfocusTestCredentials)
	if err != nil {
		t.Fatalf("search workspaces: %v", err)
	}
	if method != http.MethodPost || path != "/workspaces/search" || body["bogus"] != nil || body["archived"] != true || body["filter"] == nil {
		t.Fatalf("request = %s %s body=%v", method, path, body)
	}
	if len(out.(map[string]any)["workspaces"].([]any)) != 1 || out.(map[string]any)["totalItems"] != 7 {
		t.Fatalf("out = %#v", out)
	}

	if _, err := airfocusExecute(executor, "airfocus.get_item", map[string]any{"workspaceId": "w1", "itemId": "i1"}, airfocusTestCredentials); err != nil {
		t.Fatalf("get item: %v", err)
	}
	if path != "/workspaces/w1/items/i1" {
		t.Fatalf("path = %s", path)
	}

	out, err = airfocusExecute(executor, "airfocus.create_item", map[string]any{"workspaceId": "w1", "name": "New", "order": 2, "bogus": 1}, airfocusTestCredentials)
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	if body["name"] != "New" || body["order"] != float64(2) || body["bogus"] != nil {
		t.Fatalf("body = %v", body)
	}
	if out.(map[string]any)["item"].(map[string]any)["id"] != "new" {
		t.Fatalf("out = %#v", out)
	}

	out, err = airfocusExecute(executor, "airfocus.delete_item", map[string]any{"workspaceId": "w1", "itemId": "i1"}, airfocusTestCredentials)
	if err != nil {
		t.Fatalf("delete item: %v", err)
	}
	if out.(map[string]any)["deleted"] != true || out.(map[string]any)["itemId"] != "i1" {
		t.Fatalf("out = %#v", out)
	}
}

func TestAirfocusIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"email":"ada@example.com"}`)
	})
	executor := &airfocusExecutor{client: server.Client(), baseURL: server.URL}
	identity, err := executor.QueryIdentity(context.Background(), airfocusTestCredentials)
	if err != nil || identity != "ada@example.com" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	status := http.StatusUnauthorized
	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"bad token"}`)
	})
	executor = &airfocusExecutor{client: server.Client(), baseURL: server.URL}
	_, err = executor.QueryIdentity(context.Background(), airfocusTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestAirfocusInvalidInput(t *testing.T) {
	t.Parallel()
	executor := airfocusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"airfocus.get_workspace", map[string]any{}},
		{"airfocus.get_item", map[string]any{"workspaceId": "w"}},
		{"airfocus.create_item", map[string]any{"workspaceId": "w"}},
		{"airfocus.update_item", map[string]any{"workspaceId": "w"}},
		{"airfocus.delete_item", map[string]any{"itemId": "i"}},
	} {
		_, err := airfocusExecute(executor, test.action, test.input, airfocusTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := airfocusExecute(executor, "airfocus.unknown", nil, airfocusTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAirfocusUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"airfocus says no"}`)
	})
	executor := &airfocusExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "provider_error"},
		{http.StatusNotFound, "provider_error"},
		{http.StatusConflict, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := airfocusExecute(executor, "airfocus.get_profile", map[string]any{}, airfocusTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAirfocusCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := airfocusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := airfocusExecute(executor, "airfocus.get_profile", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAirfocusInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, response := range map[string]string{
		"profile array":    `[]`,
		"search not items": `{"items":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := airfocusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, response)
			})
			action := "airfocus.get_profile"
			if name == "search not items" {
				action = "airfocus.search_workspaces"
			}
			_, err := airfocusExecute(executor, action, map[string]any{}, airfocusTestCredentials)
			if name == "search not items" {
				if err != nil {
					t.Fatalf("search: %v", err)
				}
				return
			}
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}
