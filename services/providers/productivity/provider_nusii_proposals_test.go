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

const nusiiProposalsTestCredentials = `{"apiKey":"nusii-secret"}`

func newNusiiProposalsTestExecutor(t *testing.T, handler http.HandlerFunc) *nusiiProposalsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNusiiProposalsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/"
	return executor
}

func TestNusiiProposalsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   any
	}{
		{"nusii_proposals.get_account", nil, http.MethodGet, "/account/me", "", nil},
		{"nusii_proposals.list_clients", map[string]any{"page": 2, "per": 10}, http.MethodGet, "/clients", "page=2&per=10", nil},
		{"nusii_proposals.get_client", map[string]any{"id": 12}, http.MethodGet, "/clients/12", "", nil},
		{"nusii_proposals.create_client", map[string]any{"email": "a@b.com", "name": "Ada"}, http.MethodPost, "/clients", "", map[string]any{"client": map[string]any{"email": "a@b.com", "name": "Ada"}}},
		{"nusii_proposals.list_proposals", map[string]any{"status": "draft", "recipient_emails": []any{"a@b.com", "c@d.com"}}, http.MethodGet, "/proposals", "recipient_emails=a%40b.com%2Cc%40d.com&status=draft", nil},
		{"nusii_proposals.get_proposal", map[string]any{"id": "P1"}, http.MethodGet, "/proposals/P1", "", nil},
		{"nusii_proposals.create_proposal", map[string]any{"title": "Deal"}, http.MethodPost, "/proposals", "", map[string]any{"proposal": map[string]any{"title": "Deal"}}},
		{"nusii_proposals.update_proposal", map[string]any{"id": "P1", "title": "Deal 2"}, http.MethodPut, "/proposals/P1", "", map[string]any{"title": "Deal 2"}},
		{"nusii_proposals.archive_proposal", map[string]any{"id": "P1"}, http.MethodPut, "/proposals/P1/archive", "", nil},
		{"nusii_proposals.send_proposal", map[string]any{"id": "P1", "email": "a@b.com"}, http.MethodPut, "/proposals/P1/send_proposal", "", map[string]any{"email": "a@b.com"}},
		{"nusii_proposals.list_templates", map[string]any{"public_templates": true}, http.MethodGet, "/templates", "public_templates=true", nil},
		{"nusii_proposals.get_template", map[string]any{"id": 3}, http.MethodGet, "/templates/3", "", nil},
		{"nusii_proposals.list_users", map[string]any{"page": 1}, http.MethodGet, "/users", "page=1", nil},
		{"nusii_proposals.list_themes", nil, http.MethodGet, "/themes", "", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNusiiProposalsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("authorization") != "Token token=nusii-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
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
				_, _ = w.Write([]byte(`{"data":{"id":"1"}}`))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: nusiiProposalsTestCredentials,
				Input:       tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
		})
	}
}

func TestNusiiProposalsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNusiiProposalsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/proposals/bad" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"bad nusii-secret request"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"nusii_proposals.get_client", nil},
		{"nusii_proposals.create_client", map[string]any{"name": "Ada"}},
		{"nusii_proposals.update_proposal", map[string]any{"id": "P1"}},
		{"nusii_proposals.send_proposal", map[string]any{"id": "P1"}},
		{"nusii_proposals.list_proposals", map[string]any{"status": "unknown"}},
		{"nusii_proposals.list_clients", map[string]any{"page": 0}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: nusiiProposalsTestCredentials,
			Input:       tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nusii_proposals.unknown",
		Credentials: nusiiProposalsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nusii_proposals.get_account",
		Credentials: `not json`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nusii_proposals.get_proposal",
		Credentials: nusiiProposalsTestCredentials,
		Input:       map[string]any{"id": "bad"},
	})
	if err == nil || strings.Contains(err.Error(), "nusii-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nusii_proposals.get_account",
		Credentials: nusiiProposalsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
