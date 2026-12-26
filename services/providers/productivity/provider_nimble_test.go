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

const nimbleTestCredentials = `{"apiKey":"nimble-secret"}`

func newNimbleTestExecutor(t *testing.T, handler http.HandlerFunc) *nimbleExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNimbleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNimbleActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   map[string]any
	}{
		{"nimble.list_contacts", map[string]any{"keyword": "ada", "fields": []any{"firstName", "lastName"}, "page": 2, "perPage": 10, "recordType": "person", "includeTags": "vip"}, http.MethodGet, "/contacts", "fields=firstName%2ClastName&keyword=ada&page=2&per_page=10&record_type=person&tags=vip", nil},
		{"nimble.get_contact", map[string]any{"contactId": "c1", "fields": []any{"firstName"}}, http.MethodGet, "/contact/c1", "fields=firstName", nil},
		{"nimble.create_contact", map[string]any{"fields": map[string]any{"firstName": "Ada"}, "ownerId": "u1"}, http.MethodPost, "/contact", "", map[string]any{"fields": map[string]any{"firstName": "Ada"}, "owner_id": "u1"}},
		{"nimble.update_contact", map[string]any{"contactId": "c1", "replaceFields": true, "fields": map[string]any{"lastName": "Lovelace"}}, http.MethodPut, "/contact/c1", "type=1", map[string]any{"fields": map[string]any{"lastName": "Lovelace"}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNimbleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer nimble-secret" {
					t.Errorf("missing bearer auth")
				}
				if tc.body != nil {
					var got map[string]any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					wantJSON, _ := json.Marshal(tc.body)
					gotJSON, _ := json.Marshal(got)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"resources":[],"meta":{}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: nimbleTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNimbleValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNimbleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"nimble-secret rejected"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"nimble.get_contact", map[string]any{}},
		{"nimble.update_contact", map[string]any{"contactId": "c1"}},
		{"nimble.update_contact", map[string]any{"contactId": "c1", "fields": map[string]any{}}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: nimbleTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nimble.list_contacts", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nimble.list_contacts", Credentials: nimbleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "nimble-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nimble.unknown", Credentials: nimbleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNimbleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nimble.list_contacts", Credentials: nimbleTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
