package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tursoTestCredentials = `{"apiKey":"turso-secret"}`

func newTursoTestExecutor(t *testing.T, handler http.HandlerFunc) *tursoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTursoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTursoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		listKey  string
		objKey   string
	}{
		{"turso.list_organizations", nil, http.MethodGet, "/v1/organizations", "organizations", ""},
		{"turso.get_organization", map[string]any{"organizationSlug": "acme"}, http.MethodGet, "/v1/organizations/acme", "", "organization"},
		{"turso.list_locations", nil, http.MethodGet, "/v1/locations", "locations", ""},
		{"turso.list_groups", map[string]any{"organizationSlug": "acme"}, http.MethodGet, "/v1/organizations/acme/groups", "groups", ""},
		{"turso.get_group", map[string]any{"organizationSlug": "acme", "name": "g1"}, http.MethodGet, "/v1/organizations/acme/groups/g1", "", "group"},
		{"turso.create_group", map[string]any{"organizationSlug": "acme", "name": "g1", "location": "ams", "extensions": []any{"ttl"}}, http.MethodPost, "/v1/organizations/acme/groups", "", "group"},
		{"turso.list_databases", map[string]any{"organizationSlug": "acme"}, http.MethodGet, "/v1/organizations/acme/databases", "databases", ""},
		{"turso.get_database", map[string]any{"organizationSlug": "acme", "name": "db1"}, http.MethodGet, "/v1/organizations/acme/databases/db1", "", "database"},
		{"turso.create_database", map[string]any{"organizationSlug": "acme", "name": "db1", "group": "g1"}, http.MethodPost, "/v1/organizations/acme/databases", "", "database"},
		{"turso.delete_database", map[string]any{"organizationSlug": "acme", "name": "db1"}, http.MethodDelete, "/v1/organizations/acme/databases/db1", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTursoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("authorization"); got != "Bearer turso-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "turso.create_group" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("body decode: %v", err)
					}
					if body["location"] != "ams" || body["extensions"] == nil {
						t.Errorf("body = %v", body)
					}
				}
				if tc.listKey != "" {
					_, _ = w.Write([]byte(`{"` + tc.listKey + `":[{"slug":"acme","name":"item"}]}`))
				} else if tc.action == "turso.delete_database" {
					w.WriteHeader(http.StatusNoContent)
				} else {
					_, _ = w.Write([]byte(`{"` + tc.objKey + `":{"slug":"acme","name":"item"}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tursoTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record := out.(map[string]any)
			if tc.listKey != "" && len(record[tc.listKey].([]any)) != 1 {
				t.Fatalf("output = %v", record)
			}
			if tc.objKey != "" && record[tc.objKey] == nil {
				t.Fatalf("output = %v", record)
			}
			if tc.action == "turso.delete_database" && record["deleted"] != true {
				t.Fatalf("output = %v", record)
			}
		})
	}
}

func TestTursoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTursoTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"turso-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "turso.list_organizations", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "turso.get_organization", Credentials: tursoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "turso.create_group", Credentials: tursoTestCredentials,
		Input: map[string]any{"organizationSlug": "acme", "name": "g1", "location": "ams", "extensions": 5},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "turso.list_organizations", Credentials: tursoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "turso-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "turso.unknown", Credentials: tursoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
