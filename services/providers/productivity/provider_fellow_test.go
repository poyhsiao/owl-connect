package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const fellowTestCredentials = `{"apiKey":"secret","subdomain":"acme"}`

func fellowTestExecutor(t *testing.T, handler http.HandlerFunc) *fellowExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFellowExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fellowExecute(executor *fellowExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFellowExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		body   map[string]any
		key    string
		out    string
	}{
		{"fellow.get_current_user", nil, http.MethodGet, "/api/v1/me", nil, "", `{"user":{"id":"u1"}}`},
		{"fellow.list_notes", map[string]any{"limit": 10}, http.MethodPost, "/api/v1/notes", map[string]any{"limit": float64(10)}, "notes", `{"notes":{"data":[{"id":"n1"}]}}`},
		{"fellow.get_note", map[string]any{"note_id": "n/1"}, http.MethodGet, "/api/v1/note/n%2F1", nil, "note", `{"note":{"id":"n/1"}}`},
		{"fellow.list_action_items", map[string]any{"completed": false}, http.MethodPost, "/api/v1/action_items", map[string]any{"completed": false}, "action_items", `{"action_items":{"data":[]}}`},
		{"fellow.get_action_item", map[string]any{"action_item_id": "a1"}, http.MethodGet, "/api/v1/action_item/a1", nil, "action_item", `{"action_item":{"id":"a1"}}`},
		{"fellow.mark_action_item_complete", map[string]any{"action_item_id": "a1", "completed": true}, http.MethodPost, "/api/v1/action_item/a1/complete", map[string]any{"completed": true}, "action_item", `{"action_item":{"id":"a1"}}`},
		{"fellow.archive_action_item", map[string]any{"action_item_id": "a1"}, http.MethodPost, "/api/v1/action_item/a1/archive", nil, "action_item", `{"action_item":{"id":"a1"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, apiKey string
			var body map[string]any
			executor := fellowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, apiKey = r.Method, r.URL.EscapedPath(), r.Header.Get("X-API-KEY")
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.out))
			})

			out, err := fellowExecute(executor, tc.action, tc.input, fellowTestCredentials)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || apiKey != "secret" {
				t.Fatalf("request = %s %s apiKey=%q", method, path, apiKey)
			}
			for key, want := range tc.body {
				if got, ok := body[key]; !ok || got != want {
					t.Fatalf("body %s = %#v, want %#v", key, got, want)
				}
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %#v", out)
			}
			if tc.key != "" {
				if _, ok := record[tc.key].(map[string]any); !ok {
					t.Fatalf("output missing %s: %#v", tc.key, record)
				}
			}
		})
	}
}

func TestFellowExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := fellowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
	}{
		{"fellow.unknown", nil, fellowTestCredentials, contract.ErrActionNotFound.Code},
		{"fellow.get_note", nil, fellowTestCredentials, contract.ErrInvalidInput.Code},
		{"fellow.get_action_item", nil, fellowTestCredentials, contract.ErrInvalidInput.Code},
		{"fellow.mark_action_item_complete", nil, fellowTestCredentials, contract.ErrInvalidInput.Code},
		{"fellow.mark_action_item_complete", map[string]any{"action_item_id": "a1", "completed": "yes"}, fellowTestCredentials, contract.ErrInvalidInput.Code},
		{"fellow.archive_action_item", nil, fellowTestCredentials, contract.ErrInvalidInput.Code},
		{"fellow.get_current_user", nil, `{"apiKey":"secret"}`, contract.ErrCredentialInvalid.Code},
		{"fellow.get_current_user", nil, `{"apiKey":"secret","subdomain":"bad/host"}`, contract.ErrCredentialInvalid.Code},
		{"fellow.get_current_user", nil, `{"apiKey":"secret","subdomain":"-bad-"}`, contract.ErrCredentialInvalid.Code},
	}
	for _, tc := range cases {
		_, err := fellowExecute(executor, tc.action, tc.input, tc.credentials)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFellowExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := fellowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":"secret","subdomain":"acme"}`[:22]} {
		_, err := fellowExecute(executor, "fellow.get_current_user", nil, credentials)
		if err == nil {
			t.Fatalf("expected error for credentials %q", credentials)
		}
	}
	_, err := fellowExecute(executor, "fellow.get_current_user", nil, fellowTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := fellowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = fellowExecute(rateLimited, "fellow.get_current_user", nil, fellowTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
