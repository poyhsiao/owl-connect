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

const amazingMarvinTestCredentials = `{"apiKey":"secret"}`

func amazingMarvinTestExecutor(t *testing.T, handler http.HandlerFunc) *amazingMarvinExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &amazingMarvinExecutor{client: server.Client(), baseURL: server.URL}
}

func amazingMarvinExecute(executor *amazingMarvinExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAmazingMarvinRequests(t *testing.T) {
	t.Parallel()
	var method, path, query, apiToken, autoComplete string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		apiToken, autoComplete = r.Header.Get("X-API-Token"), r.Header.Get("X-Auto-Complete")
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		switch r.URL.Path {
		case "/addTask":
			_, _ = io.WriteString(w, `{"_id":"t1"}`)
		case "/addProject":
			_, _ = io.WriteString(w, `{}`)
		case "/markDone":
			w.WriteHeader(http.StatusNoContent)
		case "/todayItems":
			_, _ = io.WriteString(w, `[{"_id":"1"}]`)
		case "/doneItems", "/children", "/labels":
			_, _ = io.WriteString(w, `[]`)
		case "/dueItems":
			_, _ = io.WriteString(w, `[{"_id":"2"}]`)
		case "/categories":
			_, _ = io.WriteString(w, `[{"_id":"c"}]`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	executor := &amazingMarvinExecutor{client: server.Client(), baseURL: server.URL}

	out, err := amazingMarvinExecute(executor, "amazing_marvin.create_task", map[string]any{
		"title":        "Write",
		"autoComplete": false,
		"labelIds":     []any{"l1", "l2"},
	}, amazingMarvinTestCredentials)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if method != http.MethodPost || path != "/addTask" || apiToken != "secret" || autoComplete != "false" {
		t.Fatalf("request = %s %s token=%s auto=%s", method, path, apiToken, autoComplete)
	}
	if body["title"] != "Write" || body["autoComplete"] != nil || len(body["labelIds"].([]any)) != 2 {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["result"].(map[string]any)["_id"] != "t1" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := amazingMarvinExecute(executor, "amazing_marvin.create_project", map[string]any{"title": "P", "day": nil}, amazingMarvinTestCredentials); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if body["day"] != nil {
		t.Fatalf("body = %#v", body)
	}

	out, err = amazingMarvinExecute(executor, "amazing_marvin.complete_task", map[string]any{"itemId": "t1"}, amazingMarvinTestCredentials)
	if err != nil {
		t.Fatalf("complete task: %v", err)
	}
	if out.(map[string]any)["result"] != nil {
		t.Fatalf("out = %#v", out)
	}

	out, err = amazingMarvinExecute(executor, "amazing_marvin.list_today_items", map[string]any{"date": "2026-01-02"}, amazingMarvinTestCredentials)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	if method != http.MethodGet || path != "/todayItems" || query != "date=2026-01-02" {
		t.Fatalf("request = %s %s?%s", method, path, query)
	}
	if len(out.(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	for _, action := range []string{"amazing_marvin.list_done_items", "amazing_marvin.list_due_items", "amazing_marvin.list_children", "amazing_marvin.list_categories", "amazing_marvin.list_labels"} {
		if _, err := amazingMarvinExecute(executor, action, map[string]any{"parentId": "p1"}, amazingMarvinTestCredentials); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
	if query != "parentId=p1" {
		t.Fatalf("query = %s", query)
	}
}

func TestAmazingMarvinInvalidInput(t *testing.T) {
	t.Parallel()
	executor := amazingMarvinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	_, err := amazingMarvinExecute(executor, "amazing_marvin.unknown", nil, amazingMarvinTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAmazingMarvinUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"marvin says no"}`)
	})
	executor := &amazingMarvinExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "provider_error"},
		{http.StatusNotFound, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := amazingMarvinExecute(executor, "amazing_marvin.list_today_items", nil, amazingMarvinTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAmazingMarvinCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := amazingMarvinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := amazingMarvinExecute(executor, "amazing_marvin.list_today_items", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAmazingMarvinInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, response := range map[string]string{
		"not an array":    `{"items":[]}`,
		"non-json on get": `plain text`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := amazingMarvinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, response)
			})
			_, err := amazingMarvinExecute(executor, "amazing_marvin.list_categories", nil, amazingMarvinTestCredentials)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}
