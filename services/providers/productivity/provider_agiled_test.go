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

const agiledTestCredentials = `{"apiKey":"token","brand":"https://acme.agiled.app"}`

func agiledTestExecutor(t *testing.T, handler http.HandlerFunc) *agiledExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &agiledExecutor{client: server.Client(), baseURL: server.URL}
}

func agiledExecute(executor *agiledExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAgiledRequests(t *testing.T) {
	t.Parallel()
	var method, path, token, brand string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, token, brand = r.Method, r.URL.Path, r.URL.Query().Get("api_token"), r.Header.Get("Brand")
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		switch r.Method {
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet:
			if r.URL.Path == "/contacts" {
				_, _ = io.WriteString(w, `{"data":[{"id":1},{"id":2}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"data":{"id":5,"first_name":"Ada"}}`)
		default:
			_, _ = io.WriteString(w, `{"data":{"id":9,"first_name":"Ada"}}`)
		}
	})
	executor := &agiledExecutor{client: server.Client(), baseURL: server.URL}

	out, err := agiledExecute(executor, "agiled.list_contacts", map[string]any{}, agiledTestCredentials)
	if err != nil {
		t.Fatalf("list contacts: %v", err)
	}
	if method != http.MethodGet || path != "/contacts" || token != "token" || brand != "https://acme.agiled.app" {
		t.Fatalf("request = %s %s token=%s brand=%s", method, path, token, brand)
	}
	if len(out.(map[string]any)["contacts"].([]any)) != 2 {
		t.Fatalf("out = %#v", out)
	}

	out, err = agiledExecute(executor, "agiled.get_contact", map[string]any{"id": 5}, agiledTestCredentials)
	if err != nil {
		t.Fatalf("get contact: %v", err)
	}
	if path != "/contact/5" || out.(map[string]any)["contact"].(map[string]any)["first_name"] != "Ada" {
		t.Fatalf("request = %s out=%#v", path, out)
	}

	if _, err := agiledExecute(executor, "agiled.create_task", map[string]any{"heading": "Ship", "project_id": 3}, agiledTestCredentials); err != nil {
		t.Fatalf("create task: %v", err)
	}
	if method != http.MethodPost || path != "/tasks" || body["heading"] != "Ship" {
		t.Fatalf("request = %s %s body=%v", method, path, body)
	}

	out, err = agiledExecute(executor, "agiled.delete_project", map[string]any{"id": 3}, agiledTestCredentials)
	if err != nil {
		t.Fatalf("delete project: %v", err)
	}
	if method != http.MethodDelete || path != "/projects/3" || out.(map[string]any)["deleted"] != true {
		t.Fatalf("request = %s %s out=%#v", method, path, out)
	}
}

func TestAgiledBrandAndIdentity(t *testing.T) {
	t.Parallel()
	var brand string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		brand = r.Header.Get("Brand")
		_, _ = io.WriteString(w, `{"data":[{"id":7,"email":"ada@example.com"}]}`)
	})
	executor := &agiledExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"apiKey":"token","brand":"https://acme.agiled.app/some/path"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if identity != "7" || brand != "https://acme.agiled.app" {
		t.Fatalf("identity = %s brand = %s", identity, brand)
	}

	status := http.StatusUnauthorized
	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"bad token"}`)
	})
	executor = &agiledExecutor{client: server.Client(), baseURL: server.URL}
	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestAgiledInvalidInput(t *testing.T) {
	t.Parallel()
	executor := agiledTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, input := range []map[string]any{{}, {"id": 0}, {"id": -1}, {"id": 1.5}, {"id": "1"}} {
		_, err := agiledExecute(executor, "agiled.get_task", input, agiledTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := agiledExecute(executor, "agiled.unknown", nil, agiledTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAgiledUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"agiled says no"}`)
	})
	executor := &agiledExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusUnprocessableEntity, "invalid_input"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := agiledExecute(executor, "agiled.list_tasks", map[string]any{}, agiledTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAgiledCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := agiledTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{
		"",
		"not-json",
		`{}`,
		`{"apiKey":"  ","brand":"https://acme.agiled.app"}`,
		`{"apiKey":"token"}`,
		`{"apiKey":"token","brand":"http://acme.agiled.app"}`,
		`{"apiKey":"token","brand":"not a url"}`,
	} {
		_, err := agiledExecute(executor, "agiled.list_tasks", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAgiledInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, response := range map[string]string{
		"invalid json":  `not json`,
		"list not data": `{"data":{}}`,
		"object data":   `{"data":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := agiledTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, response)
			})
			action := "agiled.list_contacts"
			if name == "object data" {
				action = "agiled.get_contact"
			}
			var input map[string]any
			if action == "agiled.get_contact" {
				input = map[string]any{"id": 1}
			}
			_, err := agiledExecute(executor, action, input, agiledTestCredentials)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}
