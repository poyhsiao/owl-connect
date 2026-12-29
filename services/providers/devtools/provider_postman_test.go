package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const postmanTestCredentials = `{"apiKey":"postman-secret"}`

func newPostmanTestExecutor(t *testing.T, handler http.HandlerFunc) *postmanExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPostmanExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPostmanActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		accept string
		check  func(t *testing.T, body map[string]any)
	}{
		{"postman.get_authenticated_user", map[string]any{}, http.MethodGet, "/me", "", "application/json", nil},
		{"postman.create_an_api", map[string]any{"workspace_id": "w1", "api": map[string]any{"name": "Demo"}}, http.MethodPost, "/apis", "workspaceId=w1", "application/vnd.api.v10+json", func(t *testing.T, body map[string]any) {
			api, _ := body["api"].(map[string]any)
			if api["name"] != "Demo" {
				t.Fatalf("body=%#v", body)
			}
		}},
		{"postman.get_an_api", map[string]any{"api_id": "a1"}, http.MethodGet, "/apis/a1", "", "application/vnd.api.v10+json", nil},
		{"postman.create_a_collection_comment", map[string]any{"api_id": "a1", "collection_id": "c1", "body": "Nice"}, http.MethodPost, "/apis/a1/collections/c1/comments", "", "application/json", func(t *testing.T, body map[string]any) {
			if body["body"] != "Nice" {
				t.Fatalf("body=%#v", body)
			}
		}},
		{"postman.get_all_workspaces", map[string]any{"type": "personal"}, http.MethodGet, "/workspaces", "type=personal", "application/json", nil},
		{"postman.delete_an_api", map[string]any{"api_id": "a1"}, http.MethodDelete, "/apis/a1", "", "application/vnd.api.v10+json", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, query, accept, key string
			var body map[string]any
			executor := newPostmanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query, accept, key = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Accept"), r.Header.Get("x-api-key")
				if r.Body != nil {
					_ = json.NewDecoder(r.Body).Decode(&body)
				}
				if tc.method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = io.WriteString(w, `{"id":"x"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: postmanTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || query != tc.query || accept != tc.accept || key != "postman-secret" || out == nil {
				t.Fatalf("%s %s?%s accept=%q key=%q out=%#v", method, path, query, accept, key, out)
			}
			if tc.check != nil {
				tc.check(t, body)
			}
		})
	}
}

func TestPostmanValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPostmanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"postman-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"postman.get_an_api", map[string]any{}},
		{"postman.get_a_team_user", map[string]any{}},
		{"postman.import_openapi", map[string]any{"type": "file", "input": "x"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: postmanTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postman.unknown", Credentials: postmanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "postman.get_authenticated_user", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postman.get_authenticated_user", Credentials: postmanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "postman-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPostmanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postman.get_authenticated_user", Credentials: postmanTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
