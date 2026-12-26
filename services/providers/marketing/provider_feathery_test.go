package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func featheryTestExecutor(t *testing.T, handler http.HandlerFunc) *featheryExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFeatheryExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func featheryExecute(executor *featheryExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFeatheryExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  map[string]string
		body   map[string]any
		bodyIn string
		key    string
	}{
		{"feathery.get_account_info", nil, http.MethodGet, "/api/account/", nil, nil, `{"team":"t1"}`, "account"},
		{"feathery.list_forms", map[string]any{"tags": []any{"a", "b"}}, http.MethodGet, "/api/form/", map[string]string{"tags": "a"}, nil, `[{"id":"f1"}]`, "forms"},
		{"feathery.get_form_schema", map[string]any{"form_id": "f/1"}, http.MethodGet, "/api/form/f%2F1/schema/", nil, nil, `{"fields":[]}`, "schema"},
		{"feathery.create_or_update_form_submissions", map[string]any{"form_id": "f1", "submissions": []any{map[string]any{"field": 1}}}, http.MethodPost, "/api/form/f1/submission/", nil, map[string]any{"submissions": []any{map[string]any{"field": float64(1)}}}, `{"created":1}`, "result"},
		{"feathery.list_hidden_fields", nil, http.MethodGet, "/api/field/hidden/", nil, nil, `{"hidden_fields":[{"field_id":"h1"}]}`, "hiddenFields"},
		{"feathery.create_hidden_field", map[string]any{"field_id": "h1"}, http.MethodPost, "/api/field/hidden/", nil, map[string]any{"field_id": "h1"}, `{"field_id":"h1"}`, "hiddenField"},
		{"feathery.edit_hidden_field", map[string]any{"field_id": "h1", "new_field_id": "h2"}, http.MethodPatch, "/api/field/hidden/h1/", nil, map[string]any{"field_id": "h2"}, `{"field_id":"h2"}`, "hiddenField"},
		{"feathery.delete_hidden_field", map[string]any{"field_id": "h1"}, http.MethodDelete, "/api/field/hidden/h1/", nil, nil, `{}`, "field_id"},
		{"feathery.list_users", map[string]any{"created_after": "2024-01-01"}, http.MethodGet, "/api/user/", map[string]string{"created_after": "2024-01-01"}, nil, `[{"id":"u1"}]`, "users"},
		{"feathery.get_user_data", map[string]any{"id": "u1"}, http.MethodGet, "/api/user/field/", map[string]string{"id": "u1"}, nil, `[{"name":"email"}]`, "fields"},
		{"feathery.get_user_session", map[string]any{"user_id": "u1"}, http.MethodGet, "/api/user/u1/session/", nil, nil, `{"token":"s1"}`, "session"},
		{"feathery.create_or_fetch_user", map[string]any{"id": "u1"}, http.MethodPost, "/api/user/", nil, map[string]any{"id": "u1"}, `{"id":"u1"}`, "user"},
		{"feathery.delete_user", map[string]any{"id": "u1"}, http.MethodDelete, "/api/user/u1/", nil, nil, `{}`, "id"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, auth string
			var query url.Values
			var body map[string]any
			executor := featheryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth, query = r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization"), r.URL.Query()
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.bodyIn))
			})

			out, err := featheryExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || auth != "Token secret" {
				t.Fatalf("request = %s %s auth=%q", method, path, auth)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			for key, want := range tc.body {
				got, ok := body[key]
				if !ok || !reflect.DeepEqual(got, want) {
					t.Fatalf("body %s = %#v, want %#v", key, got, want)
				}
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %#v", out)
			}
			if _, exists := record[tc.key]; !exists {
				t.Fatalf("output missing %s: %#v", tc.key, record)
			}
		})
	}
}

func TestFeatheryExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := featheryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"feathery.unknown", nil, contract.ErrActionNotFound.Code},
		{"feathery.get_form_schema", nil, contract.ErrInvalidInput.Code},
		{"feathery.create_hidden_field", map[string]any{}, contract.ErrInvalidInput.Code},
		{"feathery.edit_hidden_field", map[string]any{"field_id": "h1"}, contract.ErrInvalidInput.Code},
		{"feathery.delete_hidden_field", nil, contract.ErrInvalidInput.Code},
		{"feathery.list_users", map[string]any{"filter_field_id": "h1"}, contract.ErrInvalidInput.Code},
		{"feathery.get_user_session", nil, contract.ErrInvalidInput.Code},
		{"feathery.create_or_fetch_user", nil, contract.ErrInvalidInput.Code},
		{"feathery.delete_user", nil, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := featheryExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFeatheryExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := featheryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"invalid secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := featheryExecute(executor, "feathery.get_account_info", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := featheryExecute(executor, "feathery.get_account_info", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked in error: %v", err)
	}

	rateLimited := featheryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = featheryExecute(rateLimited, "feathery.get_account_info", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
