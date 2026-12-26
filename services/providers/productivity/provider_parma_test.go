package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const parmaTestCredentials = `{"apiKey":"parma-secret"}`

func newParmaTestExecutor(t *testing.T, handler http.HandlerFunc) *parmaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewParmaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestParmaActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"parma.get_current_user", http.MethodGet, "/api/v1/users/me", nil},
		{"parma.list_deals", http.MethodGet, "/api/v1/deals?page=2", map[string]any{"page": 2}},
		{"parma.get_deal", http.MethodGet, "/api/v1/deals/D1", map[string]any{"id": "D1"}},
		{"parma.create_note", http.MethodPost, "/api/v1/notes", map[string]any{"relationship_ids": []any{"R1"}, "body": "note"}},
		{"parma.update_note", http.MethodPatch, "/api/v1/notes/N1", map[string]any{"id": "N1", "body": "new"}},
		{"parma.list_relationship_groups", http.MethodGet, "/api/v1/relationships/R1/groups", map[string]any{"relationship_id": "R1"}},
		{"parma.add_relationship_to_group", http.MethodPost, "/api/v1/relationships/R1/groups", map[string]any{"relationship_id": "R1", "group_id": "G1"}},
		{"parma.remove_relationship_from_group", http.MethodDelete, "/api/v1/relationships/R1/groups/RG1", map[string]any{"relationship_id": "R1", "relationship_group_id": "RG1"}},
		{"parma.create_relationship", http.MethodPost, "/api/v1/relationships", map[string]any{"name": "Ada", "group_ids": []any{"G1"}}},
		{"parma.update_relationship", http.MethodPatch, "/api/v1/relationships/R1", map[string]any{"id": "R1", "name": "Ada"}},
		{"parma.delete_relationship", http.MethodDelete, "/api/v1/relationships/R1", map[string]any{"id": "R1"}},
		{"parma.list_stages", http.MethodGet, "/api/v1/stages", nil},
		{"parma.get_stage", http.MethodGet, "/api/v1/stages/S1", map[string]any{"id": "S1"}},
		{"parma.list_users", http.MethodGet, "/api/v1/users", nil},
		{"parma.get_user", http.MethodGet, "/api/v1/users/U1", map[string]any{"id": "U1"}},
		{"parma.list_pipelines", http.MethodGet, "/api/v1/pipelines", nil},
		{"parma.get_pipeline", http.MethodGet, "/api/v1/pipelines/P1", map[string]any{"id": "P1"}},
		{"parma.list_groups", http.MethodGet, "/api/v1/groups?query=a", map[string]any{"query": "a"}},
		{"parma.list_notes", http.MethodGet, "/api/v1/notes", nil},
		{"parma.list_relationship_notes", http.MethodGet, "/api/v1/relationships/R1/notes", map[string]any{"relationship_id": "R1"}},
		{"parma.list_relationships", http.MethodGet, "/api/v1/relationships?type=person", map[string]any{"type": "person"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newParmaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer parma-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(`{"id":"1"}`))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: parmaTestCredentials, Input: tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
		})
	}
}

func TestParmaValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newParmaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"parma-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parma.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parma.get_deal", Credentials: parmaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parma.get_current_user", Credentials: parmaTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "parma-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parma.unknown", Credentials: parmaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
