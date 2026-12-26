package productivity

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const arofloTestCredentials = `{"apiKey":"token"}`

func arofloTestExecutor(t *testing.T, handler http.HandlerFunc) *arofloExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &arofloExecutor{client: server.Client(), baseURL: server.URL}
}

func arofloExecute(executor *arofloExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestArofloRequests(t *testing.T) {
	t.Parallel()
	var method, path, authorization string
	var query map[string][]string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization = r.Method, r.URL.Path, r.Header.Get("Authorization")
		query = r.URL.Query()
		switch r.URL.Path {
		case "/healthcheck":
			_, _ = io.WriteString(w, `{"status":"ok","uptime":42}`)
		case "/clients":
			_, _ = io.WriteString(w, `{"count":2,"items":[{"id":"c1","name":"Acme"},{"id":"c2","name":"Beta","individual":true,"_links":{"self":"x"}}],"page":{"count":1,"number":1,"size":2}}`)
		case "/clients/c1":
			_, _ = io.WriteString(w, `{"id":"c1","name":"Acme","shortName":"AC","website":null}`)
		case "/tasks":
			_, _ = io.WriteString(w, `{"items":[{"id":"t1","name":"Fix","status":"open","jobNumber":12,"dueDate":null,"client":{"id":"c1"}}]}`)
		case "/tasks/t1":
			_, _ = io.WriteString(w, `{"id":"t1","name":"Fix","description":"Broken","location":{"id":"l1"}}`)
		case "/users":
			_, _ = io.WriteString(w, `{"items":[{"id":"u1","givenName":"Ada","email":null,"isArchived":false}]}`)
		case "/users/u1":
			_, _ = io.WriteString(w, `{"id":"u1","givenName":"Ada","mobile":"123","position":"Engineer"}`)
		default:
			http.NotFound(w, r)
		}
	})
	executor := &arofloExecutor{client: server.Client(), baseURL: server.URL}

	out, err := arofloExecute(executor, "aroflo.get_health_status", map[string]any{"fields": "id"}, arofloTestCredentials)
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	if method != http.MethodGet || path != "/healthcheck" || authorization != "Bearer token" {
		t.Fatalf("request = %s %s auth=%s", method, path, authorization)
	}
	if out.(map[string]any)["status"] != "ok" || out.(map[string]any)["uptime"] != 42 {
		t.Fatalf("health out = %#v", out)
	}
	if len(query) != 0 {
		t.Fatalf("health query = %v", query)
	}

	out, err = arofloExecute(executor, "aroflo.list_clients", map[string]any{"name": "Acme", "fields": "id,name"}, arofloTestCredentials)
	if err != nil {
		t.Fatalf("list clients: %v", err)
	}
	if path != "/clients" || query["name"][0] != "Acme" || query["_fields"][0] != "id,name" {
		t.Fatalf("request = %s query=%v", path, query)
	}
	collection := out.(map[string]any)
	if collection["count"] != 2 || len(collection["items"].([]any)) != 2 {
		t.Fatalf("clients out = %#v", collection)
	}
	if page := collection["page"].(map[string]any); page["size"] != 2 {
		t.Fatalf("page = %#v", page)
	}
	if second := collection["items"].([]any)[1].(map[string]any); second["individual"] != true || second["links"] == nil {
		t.Fatalf("second client = %#v", second)
	}

	out, err = arofloExecute(executor, "aroflo.get_client", map[string]any{"clientId": "c1"}, arofloTestCredentials)
	if err != nil {
		t.Fatalf("get client: %v", err)
	}
	client := out.(map[string]any)
	if path != "/clients/c1" || client["shortName"] != "AC" {
		t.Fatalf("request = %s client=%#v", path, client)
	}
	if value, present := client["website"]; !present || value != nil {
		t.Fatalf("website = %#v present=%v", value, present)
	}

	if _, err := arofloExecute(executor, "aroflo.list_tasks", map[string]any{
		"status": 1, "ascending": false, "limit": 10, "clientId": "c1",
	}, arofloTestCredentials); err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if path != "/tasks" || query["status"][0] != "1" || query["ascending"][0] != "false" || query["limit"][0] != "10" || query["clientId"][0] != "c1" {
		t.Fatalf("request = %s query=%v", path, query)
	}

	out, err = arofloExecute(executor, "aroflo.get_task", map[string]any{"taskId": "t1"}, arofloTestCredentials)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if path != "/tasks/t1" || out.(map[string]any)["description"] != "Broken" {
		t.Fatalf("request = %s out=%#v", path, out)
	}

	if _, err := arofloExecute(executor, "aroflo.list_users", map[string]any{"orgId": "org1", "includeArchived": 1}, arofloTestCredentials); err != nil {
		t.Fatalf("list users: %v", err)
	}
	if path != "/users" || query["orgId"][0] != "org1" || query["includeArchived"][0] != "1" {
		t.Fatalf("request = %s query=%v", path, query)
	}

	out, err = arofloExecute(executor, "aroflo.get_user", map[string]any{"userId": "u1"}, arofloTestCredentials)
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if path != "/users/u1" || out.(map[string]any)["position"] != "Engineer" {
		t.Fatalf("request = %s out=%#v", path, out)
	}
}

func TestArofloInvalidInput(t *testing.T) {
	t.Parallel()
	executor := arofloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"aroflo.get_client", map[string]any{}},
		{"aroflo.get_task", map[string]any{}},
		{"aroflo.get_user", map[string]any{}},
		{"aroflo.list_users", map[string]any{}},
	} {
		_, err := arofloExecute(executor, test.action, test.input, arofloTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := arofloExecute(executor, "aroflo.unknown", nil, arofloTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestArofloUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"aroflo says no"}`)
	})
	executor := &arofloExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := arofloExecute(executor, "aroflo.list_clients", map[string]any{}, arofloTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestArofloCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := arofloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := arofloExecute(executor, "aroflo.list_clients", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestArofloInvalidResponse(t *testing.T) {
	t.Parallel()
	executor := arofloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})
	_, err := arofloExecute(executor, "aroflo.list_clients", map[string]any{}, arofloTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
