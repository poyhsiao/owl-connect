package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const chattermillTestCredentials = `{"apiKey":"cm-key"}`

func chattermillTestExecutor(t *testing.T, handler http.HandlerFunc) *chattermillExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChattermillExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func chattermillExecute(executor *chattermillExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestChattermillListProjects(t *testing.T) {
	t.Parallel()
	executor := chattermillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects" || r.Header.Get("Authorization") != "Bearer cm-key" {
			t.Errorf("request = %s %s %v", r.Method, r.URL.Path, r.Header)
		}
		_, _ = io.WriteString(w, `{"projects":[{"key":"p1","name":"Project"}]}`)
	})

	out, err := chattermillExecute(executor, "chattermill.list_projects", nil, chattermillTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := out.(map[string]any)
	if len(result["projects"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if _, ok := result["raw"].(map[string]any); !ok {
		t.Fatalf("raw = %#v", result["raw"])
	}
}

func TestChattermillListResponsesMapsQuery(t *testing.T) {
	t.Parallel()
	executor := chattermillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/p1/responses" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("page") != "2" || query.Get("per_page") != "10" || query.Get("theme_id") != "t1" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `{"responses":[{"id":"r1"}]}`)
	})

	out, err := chattermillExecute(executor, "chattermill.list_responses", map[string]any{
		"project": "p1",
		"page":    float64(2),
		"perPage": float64(10),
		"themeId": "t1",
	}, chattermillTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(out.(map[string]any)["responses"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
}

func TestChattermillGetTheme(t *testing.T) {
	t.Parallel()
	executor := chattermillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/p1/themes/t1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"theme":{"id":"t1","name":"Delivery"},"extra":true}`)
	})

	out, err := chattermillExecute(executor, "chattermill.get_theme", map[string]any{"project": "p1", "id": "t1"}, chattermillTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := out.(map[string]any)
	theme := result["theme"].(map[string]any)
	if theme["name"] != "Delivery" {
		t.Fatalf("theme = %#v", theme)
	}
	if result["raw"].(map[string]any)["extra"] != true {
		t.Fatalf("raw = %#v", result["raw"])
	}
}

func TestChattermillGetProject(t *testing.T) {
	t.Parallel()
	executor := chattermillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/p1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"project":{"key":"p1","name":"Project"}}`)
	})

	out, err := chattermillExecute(executor, "chattermill.get_project", map[string]any{"id": "p1"}, chattermillTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	project := out.(map[string]any)["project"].(map[string]any)
	if project["key"] != "p1" {
		t.Fatalf("project = %#v", project)
	}
}

func TestChattermillGetMetric(t *testing.T) {
	t.Parallel()
	executor := chattermillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/p1/metrics/nps" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("from") != "2026-01-01" {
			t.Errorf("query = %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"value":42}`)
	})

	out, err := chattermillExecute(executor, "chattermill.get_metric", map[string]any{
		"project": "p1",
		"type":    "nps",
		"from":    "2026-01-01",
	}, chattermillTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	metric := out.(map[string]any)["metric"].(map[string]any)
	if metric["value"] != float64(42) {
		t.Fatalf("metric = %#v", metric)
	}
}

func TestChattermillWriteAndDeleteResponse(t *testing.T) {
	t.Parallel()
	var body map[string]any
	executor := chattermillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/p1/responses/r1":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			_, _ = io.WriteString(w, `{"response":{"id":"r1"}}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/p1/responses/r1":
			_, _ = io.WriteString(w, `{"deleted":true}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	out, err := chattermillExecute(executor, "chattermill.update_response", map[string]any{
		"project":    "p1",
		"responseId": "r1",
		"response":   map[string]any{"segments": []any{"vip"}},
	}, chattermillTestCredentials)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, ok := body["response"].(map[string]any); !ok {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["response"].(map[string]any)["id"] != "r1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = chattermillExecute(executor, "chattermill.delete_response", map[string]any{"project": "p1", "responseId": "r1"}, chattermillTestCredentials)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if out.(map[string]any)["deleted"] != true {
		t.Fatalf("out = %#v", out)
	}
}

func TestChattermillInvalidInput(t *testing.T) {
	t.Parallel()
	executor := chattermillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"chattermill.list_responses", map[string]any{}},
		{"chattermill.get_project", map[string]any{}},
		{"chattermill.get_tag", map[string]any{"project": "p1"}},
		{"chattermill.get_metric", map[string]any{"project": "p1"}},
		{"chattermill.update_response", map[string]any{"project": "p1", "response": map[string]any{}}},
		{"chattermill.delete_response", map[string]any{"project": "p1"}},
	}
	for _, test := range cases {
		_, err := chattermillExecute(executor, test.action, test.input, chattermillTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := chattermillExecute(executor, "chattermill.unknown", nil, chattermillTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestChattermillUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
		{"invalid json", http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := chattermillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := chattermillExecute(executor, "chattermill.list_tags", map[string]any{"project": "p1"}, chattermillTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestChattermillCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := chattermillTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := chattermillExecute(executor, "chattermill.list_projects", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
