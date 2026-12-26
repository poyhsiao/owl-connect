package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func floatTestExecutor(t *testing.T, handler http.HandlerFunc) *floatExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &floatExecutor{client: server.Client(), baseURL: server.URL + "/v3"}
}

func floatExecute(e *floatExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"float-secret"}`,
	})
}

func TestFloatExecutorActions(t *testing.T) {
	t.Parallel()
	var path, query, auth string
	e := floatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query, auth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		w.Header().Set("x-pagination-total-count", "1")
		w.Header().Set("x-pagination-page-count", "1")
		w.Header().Set("x-pagination-current-page", "1")
		w.Header().Set("x-pagination-per-page", "20")
		switch path {
		case "/v3/accounts":
			_, _ = w.Write([]byte(`[{"account_id":1,"name":"Acme","email":"a@example.com"}]`))
		case "/v3/people":
			_, _ = w.Write([]byte(`[{"people_id":2,"name":"Jane","department":{"name":"Eng"}}]`))
		case "/v3/clients":
			_, _ = w.Write([]byte(`[{"client_id":3,"name":"Client"}]`))
		case "/v3/projects":
			_, _ = w.Write([]byte(`[{"project_id":4,"name":"Proj"}]`))
		default:
			_, _ = w.Write([]byte(`[{"task_id":5,"hours":7.5}]`))
		}
	})

	out, err := floatExecute(e, "float.list_accounts", map[string]any{"page": 1, "perPage": 20, "expand": "people_id"})
	if err != nil || path != "/v3/accounts" || auth != "Bearer float-secret" || query != "expand=people_id&page=1&per-page=20" {
		t.Fatalf("list_accounts: %v %s %s %s", err, path, auth, query)
	}
	if out.(map[string]any)["pagination"].(map[string]any)["totalCount"] != int64(1) {
		t.Fatalf("pagination = %#v", out)
	}
	if out.(map[string]any)["accounts"].([]any)[0].(map[string]any)["name"] != "Acme" {
		t.Fatalf("accounts = %#v", out)
	}

	out, err = floatExecute(e, "float.list_people", map[string]any{"active": 1, "fields": []any{"people_id", "name"}})
	if err != nil || path != "/v3/people" || query != "active=1&fields=people_id%2Cname" || out.(map[string]any)["people"].([]any)[0].(map[string]any)["departmentName"] != "Eng" {
		t.Fatalf("list_people: %v %s %s %#v", err, path, query, out)
	}

	_, err = floatExecute(e, "float.list_clients", nil)
	if err != nil || path != "/v3/clients" {
		t.Fatalf("list_clients: %v %s", err, path)
	}

	_, err = floatExecute(e, "float.list_projects", map[string]any{"clientId": 3})
	if err != nil || path != "/v3/projects" || query != "client_id=3" {
		t.Fatalf("list_projects: %v %s %s", err, path, query)
	}

	out, err = floatExecute(e, "float.list_allocations", map[string]any{"expand": "task_days"})
	if err != nil || path != "/v3/tasks" || query != "expand=task_days" || out.(map[string]any)["allocations"].([]any)[0].(map[string]any)["hours"] != 7.5 {
		t.Fatalf("list_allocations: %v %s %s %#v", err, path, query, out)
	}
}

func TestFloatExecutorValidation(t *testing.T) {
	t.Parallel()
	e := floatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := floatExecute(e, "float.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"float.list_accounts", map[string]any{"perPage": 201}},
		{"float.list_accounts", map[string]any{"expand": "bad"}},
		{"float.list_people", map[string]any{"expand": "bad"}},
		{"float.list_allocations", map[string]any{"expand": "bad"}},
		{"float.list_projects", map[string]any{"page": 0}},
	} {
		_, err = floatExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFloatExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := floatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid float-secret"}`))
	})
	_, err := floatExecute(e, "float.list_accounts", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "float-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := floatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = floatExecute(e429, "float.list_accounts", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := floatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"not":"array"}`))
	})
	_, err = floatExecute(bad, "float.list_accounts", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFloatExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := floatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "float.list_accounts", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
