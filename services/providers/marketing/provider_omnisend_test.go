package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const omnisendTestCredentials = `{"apiKey":"omnisend-secret"}`

func newOmnisendTestExecutor(t *testing.T, handler http.HandlerFunc) *omnisendExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOmnisendExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOmnisendActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   any
	}{
		{"omnisend.list_contacts", map[string]any{"limit": 5, "status": "subscribed"}, http.MethodGet, "/contacts", "limit=5&status=subscribed", nil},
		{"omnisend.get_contact", map[string]any{"contactID": "c1"}, http.MethodGet, "/contacts/c1", "", nil},
		{"omnisend.upsert_contact", map[string]any{"identifiers": []any{map[string]any{"email": "a@b.com"}}, "firstName": "Ada"}, http.MethodPost, "/contacts", "", map[string]any{"identifiers": []any{map[string]any{"email": "a@b.com"}}, "firstName": "Ada"}},
		{"omnisend.update_contact_by_id", map[string]any{"contactID": "c1", "firstName": "Ada"}, http.MethodPatch, "/contacts/c1", "", map[string]any{"firstName": "Ada"}},
		{"omnisend.update_contact_by_email", map[string]any{"email": "a@b.com", "firstName": "Ada"}, http.MethodPatch, "/contacts", "email=a%40b.com", map[string]any{"firstName": "Ada"}},
		{"omnisend.add_tags", map[string]any{"contactIDs": []any{"c1"}, "tags": []any{"vip"}}, http.MethodPost, "/contacts/tags", "", map[string]any{"contactIDs": []any{"c1"}, "tags": []any{"vip"}}},
		{"omnisend.remove_tags", map[string]any{"contactIDs": []any{"c1"}, "tags": []any{"vip"}}, http.MethodDelete, "/contacts/tags", "", map[string]any{"contactIDs": []any{"c1"}, "tags": []any{"vip"}}},
		{"omnisend.list_segments", map[string]any{"limit": 10}, http.MethodGet, "/segments", "limit=10", nil},
		{"omnisend.get_segment", map[string]any{"segmentID": "s1"}, http.MethodGet, "/segments/s1", "", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOmnisendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("authorization") != "Omnisend-API-Key omnisend-secret" || r.Header.Get("omnisend-version") != "2026-03-15" {
					t.Errorf("auth/version = %q / %q", r.Header.Get("authorization"), r.Header.Get("omnisend-version"))
				}
				if tc.body != nil {
					var got any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					have, _ := json.Marshal(got)
					if string(have) != string(want) {
						t.Errorf("body = %s, want %s", have, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(tc.action, "add_tags") || strings.HasSuffix(tc.action, "remove_tags") {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = w.Write([]byte(`{"contacts":[],"segments":[]}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: omnisendTestCredentials,
				Input:       tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
			if (strings.HasSuffix(tc.action, "add_tags") || strings.HasSuffix(tc.action, "remove_tags")) && result.(map[string]any)["success"] != true {
				t.Fatalf("tags result = %#v", result)
			}
		})
	}
}

func TestOmnisendValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOmnisendTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"omnisend-secret throttled"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"omnisend.get_contact", nil},
		{"omnisend.get_segment", nil},
		{"omnisend.upsert_contact", nil},
		{"omnisend.update_contact_by_id", map[string]any{"contactID": "c1"}},
		{"omnisend.update_contact_by_email", map[string]any{"email": "a@b.com"}},
		{"omnisend.add_tags", nil},
		{"omnisend.remove_tags", map[string]any{"contactIDs": []any{"c1"}}},
		{"omnisend.list_contacts", map[string]any{"after": "a", "before": "b"}},
		{"omnisend.list_contacts", map[string]any{"tag": "vip", "status": "subscribed"}},
		{"omnisend.list_contacts", map[string]any{"updatedAtFrom": "2026-01-01", "email": "a@b.com"}},
		{"omnisend.list_contacts", map[string]any{"limit": 0}},
		{"omnisend.list_segments", map[string]any{"limit": 51}},
		{"omnisend.update_contact_by_id", map[string]any{"contactID": "c1", "gender": "x"}},
		{"omnisend.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: omnisendTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "omnisend.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "omnisend.list_contacts",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "omnisend.list_contacts",
		Credentials: omnisendTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "omnisend-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
