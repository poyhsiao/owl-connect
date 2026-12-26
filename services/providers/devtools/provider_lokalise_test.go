package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func lokaliseTestExecutor(t *testing.T, handler http.HandlerFunc) *lokaliseExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLokaliseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLokaliseExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := lokaliseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("x-api-token") != "secret" {
			t.Errorf("x-api-token = %q", r.Header.Get("x-api-token"))
		}
		w.Header().Set("x-total-count", "12")
		switch {
		case r.URL.Path == "/projects" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"projects":[{"project_id":"p1"}]}`)
		case r.URL.Path == "/projects/p1/languages":
			_, _ = io.WriteString(w, `{"project_id":"p1","languages":[{"lang_id":"en"}]}`)
		case r.URL.Path == "/projects/p1/keys" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"project_id":"p1","keys":[{"key_id":10}]}`)
		case r.URL.Path == "/projects/p1/keys" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"project_id":"p1","keys":[{"key_id":10}]}`)
		case r.URL.Path == "/projects/p1/keys/10" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"project_id":"p1","key":{"key_id":10}}`)
		case r.URL.Path == "/projects/p1/keys/10" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"project_id":"p1","key":{"key_id":10,"key_name":"new"}}`)
		case r.URL.Path == "/projects/p1/keys/10" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"project_id":"p1","key_removed":true,"keys_locked":0}`)
		case r.URL.Path == "/projects/p1/translations" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"project_id":"p1","translations":[{"translation_id":20}]}`)
		case r.URL.Path == "/projects/p1/translations/20" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"project_id":"p1","translation":{"translation_id":20}}`)
		case r.URL.Path == "/projects/p1/translations/20" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"project_id":"p1","translation":{"translation_id":20,"translation":"Hi"}}`)
		case r.URL.Path == "/projects/p1":
			_, _ = io.WriteString(w, `{"project_id":"p1","name":"Demo"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	cases := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"lokalise.list_projects", map[string]any{"limit": 10, "include_statistics": true}, "GET /projects?include_statistics=1&limit=10"},
		{"lokalise.get_project", map[string]any{"project_id": "p1"}, "GET /projects/p1"},
		{"lokalise.list_project_languages", map[string]any{"project_id": "p1", "page": 2}, "GET /projects/p1/languages?page=2"},
		{"lokalise.list_keys", map[string]any{"project_id": "p1", "disable_references": 1}, "GET /projects/p1/keys?disable_references=1"},
		{"lokalise.create_keys", map[string]any{"project_id": "p1", "keys": []any{map[string]any{"key_name": "hi"}}}, "POST /projects/p1/keys"},
		{"lokalise.get_key", map[string]any{"project_id": "p1", "key_id": 10}, "GET /projects/p1/keys/10"},
		{"lokalise.update_key", map[string]any{"project_id": "p1", "key_id": 10, "key_name": "new"}, "PUT /projects/p1/keys/10"},
		{"lokalise.delete_key", map[string]any{"project_id": "p1", "key_id": 10}, "DELETE /projects/p1/keys/10"},
		{"lokalise.list_translations", map[string]any{"project_id": "p1", "filter_lang_id": "en"}, "GET /projects/p1/translations?filter_lang_id=en"},
		{"lokalise.get_translation", map[string]any{"project_id": "p1", "translation_id": 20}, "GET /projects/p1/translations/20"},
		{"lokalise.update_translation", map[string]any{"project_id": "p1", "translation_id": 20, "translation": "Hi"}, "PUT /projects/p1/translations/20"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any); !ok {
			t.Fatalf("%s output = %#v", test.action, out)
		}
	}
	if strings.Join(calls, ",") != "GET /projects?include_statistics=1&limit=10,GET /projects/p1,GET /projects/p1/languages?page=2,GET /projects/p1/keys?disable_references=1,POST /projects/p1/keys,GET /projects/p1/keys/10,PUT /projects/p1/keys/10,DELETE /projects/p1/keys/10,GET /projects/p1/translations?filter_lang_id=en,GET /projects/p1/translations/20,PUT /projects/p1/translations/20" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestLokaliseExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := lokaliseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "lokalise.list_projects", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"lokalise.get_project", nil, "invalid_input"},
		{"lokalise.get_key", map[string]any{"project_id": "p1"}, "invalid_input"},
		{"lokalise.create_keys", map[string]any{"project_id": "p1"}, "invalid_input"},
		{"lokalise.delete_key", map[string]any{"project_id": "p1", "key_id": "x"}, "invalid_input"},
		{"lokalise.update_translation", map[string]any{"project_id": "p1", "translation_id": 1}, "invalid_input"},
		{"lokalise.list_keys", map[string]any{"project_id": "p1", "filter_archived": "bad"}, "invalid_input"},
		{"lokalise.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = lokaliseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"limit for secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lokalise.list_projects", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
