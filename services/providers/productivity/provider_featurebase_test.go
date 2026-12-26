package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func featurebaseTestExecutor(t *testing.T, handler http.HandlerFunc) *featurebaseExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFeaturebaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func featurebaseExecute(executor *featurebaseExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFeaturebaseExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  map[string]string
		body   map[string]any
		bodyIn string
	}{
		{"featurebase.list_boards", nil, http.MethodGet, "/v2/boards", nil, nil, `{"object":"list","data":[{"id":"b1"}]}`},
		{"featurebase.get_board", map[string]any{"id": "b/1"}, http.MethodGet, "/v2/boards/b%2F1", nil, nil, `{"id":"b/1"}`},
		{"featurebase.list_posts", map[string]any{"boardId": "b1", "tags": []any{"a", "b"}, "limit": 5}, http.MethodGet, "/v2/posts", map[string]string{"boardId": "b1", "tags": "a,b", "limit": "5"}, nil, `{"object":"list","data":[]}`},
		{"featurebase.create_post", map[string]any{"title": "Idea", "boardId": "b1"}, http.MethodPost, "/v2/posts", nil, map[string]any{"title": "Idea", "boardId": "b1"}, `{"id":"p1"}`},
		{"featurebase.get_post", map[string]any{"id": "p1"}, http.MethodGet, "/v2/posts/p1", nil, nil, `{"id":"p1"}`},
		{"featurebase.update_post", map[string]any{"id": "p1", "title": "New"}, http.MethodPatch, "/v2/posts/p1", nil, map[string]any{"title": "New"}, `{"id":"p1"}`},
		{"featurebase.delete_post", map[string]any{"id": "p1"}, http.MethodDelete, "/v2/posts/p1", nil, nil, `{"id":"p1","deleted":true}`},
		{"featurebase.list_contacts", map[string]any{"contactType": "user"}, http.MethodGet, "/v2/contacts", map[string]string{"contactType": "user"}, nil, `{"object":"list","data":[]}`},
		{"featurebase.upsert_contact", map[string]any{"email": "a@example.com"}, http.MethodPost, "/v2/contacts", nil, map[string]any{"email": "a@example.com"}, `{"id":"c1"}`},
		{"featurebase.get_contact", map[string]any{"id": "c1"}, http.MethodGet, "/v2/contacts/c1", nil, nil, `{"id":"c1"}`},
		{"featurebase.delete_contact", map[string]any{"id": "c1"}, http.MethodDelete, "/v2/contacts/c1", nil, nil, `{"id":"c1","deleted":true}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, auth string
			var query url.Values
			var body map[string]any
			executor := featurebaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth, query = r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization"), r.URL.Query()
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.bodyIn))
			})

			out, err := featurebaseExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || auth != "Bearer secret" {
				t.Fatalf("request = %s %s auth=%q", method, path, auth)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			for key, want := range tc.body {
				if got, ok := body[key]; !ok || got != want {
					t.Fatalf("body %s = %#v, want %#v", key, got, want)
				}
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFeaturebaseExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := featurebaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"featurebase.unknown", nil, contract.ErrActionNotFound.Code},
		{"featurebase.get_board", nil, contract.ErrInvalidInput.Code},
		{"featurebase.get_post", nil, contract.ErrInvalidInput.Code},
		{"featurebase.update_post", nil, contract.ErrInvalidInput.Code},
		{"featurebase.delete_post", nil, contract.ErrInvalidInput.Code},
		{"featurebase.get_contact", nil, contract.ErrInvalidInput.Code},
		{"featurebase.delete_contact", nil, contract.ErrInvalidInput.Code},
		{"featurebase.upsert_contact", map[string]any{"name": "Ann"}, contract.ErrInvalidInput.Code},
		{"featurebase.create_post", map[string]any{"title": 42}, contract.ErrInvalidInput.Code},
		{"featurebase.list_posts", map[string]any{"limit": true}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := featurebaseExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFeaturebaseExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := featurebaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":"  "}`} {
		_, err := featurebaseExecute(executor, "featurebase.list_boards", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := featurebaseExecute(executor, "featurebase.list_boards", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := featurebaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = featurebaseExecute(rateLimited, "featurebase.list_boards", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
