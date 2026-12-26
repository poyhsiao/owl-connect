package devtools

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

func feltTestExecutor(t *testing.T, handler http.HandlerFunc) *feltExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFeltExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func feltExecute(executor *feltExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFeltExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  map[string]string
		body   map[string]any
		out    string
		key    string
	}{
		{"felt.get_current_user", nil, http.MethodGet, "/user", nil, nil, `{"id":"u1"}`, "user"},
		{"felt.list_projects", map[string]any{"workspace_id": "w1"}, http.MethodGet, "/projects", map[string]string{"workspace_id": "w1"}, nil, `[{"id":"p1"}]`, "projects"},
		{"felt.create_project", map[string]any{"name": "Proj"}, http.MethodPost, "/projects", nil, map[string]any{"name": "Proj"}, `{"id":"p1"}`, "project"},
		{"felt.get_project", map[string]any{"project_id": "p/1"}, http.MethodGet, "/projects/p%2F1", nil, nil, `{"id":"p/1"}`, "project"},
		{"felt.update_project", map[string]any{"project_id": "p1", "name": "New"}, http.MethodPost, "/projects/p1/update", nil, map[string]any{"name": "New"}, `{"id":"p1"}`, "project"},
		{"felt.delete_project", map[string]any{"project_id": "p1"}, http.MethodDelete, "/projects/p1", nil, nil, ``, ""},
		{"felt.create_map", map[string]any{"title": "Map", "lat": 25.0}, http.MethodPost, "/maps", nil, map[string]any{"title": "Map", "lat": float64(25)}, `{"id":"m1"}`, "map"},
		{"felt.get_map", map[string]any{"map_id": "m/1"}, http.MethodGet, "/maps/m%2F1", nil, nil, `{"id":"m/1"}`, "map"},
		{"felt.update_map", map[string]any{"map_id": "m1", "title": "New"}, http.MethodPost, "/maps/m1/update", nil, map[string]any{"title": "New"}, `{"id":"m1"}`, "map"},
		{"felt.duplicate_map", map[string]any{"map_id": "m1", "title": "Copy"}, http.MethodPost, "/maps/m1/duplicate", nil, map[string]any{"title": "Copy"}, `{"id":"m2"}`, "map"},
		{"felt.move_map", map[string]any{"map_id": "m1", "project_id": "p1"}, http.MethodPost, "/maps/m1/move", nil, map[string]any{"project_id": "p1"}, `{"id":"m1"}`, "map"},
		{"felt.delete_map", map[string]any{"map_id": "m1"}, http.MethodDelete, "/maps/m1", nil, nil, ``, ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, auth string
			var query url.Values
			var body map[string]any
			executor := feltTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth, query = r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization"), r.URL.Query()
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.out))
			})

			out, err := feltExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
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

func TestFeltExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := feltTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"felt.unknown", nil},
		{"felt.get_project", nil},
		{"felt.update_project", nil},
		{"felt.delete_project", nil},
		{"felt.get_map", nil},
		{"felt.update_map", nil},
		{"felt.duplicate_map", nil},
		{"felt.move_map", nil},
		{"felt.delete_map", nil},
		{"felt.create_map", map[string]any{"lat": "bad"}},
	}
	for _, tc := range cases {
		_, err := feltExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		code := contract.ErrInvalidInput.Code
		if tc.action == "felt.unknown" {
			code = contract.ErrActionNotFound.Code
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestFeltExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := feltTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := feltExecute(executor, "felt.get_current_user", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := feltExecute(executor, "felt.get_current_user", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := feltTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = feltExecute(rateLimited, "felt.get_current_user", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
