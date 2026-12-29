package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mongoDbAtlasTestCredentials = `{"apiKey":"atlas-public","privateKey":"atlas-private"}`

func newMongoDbAtlasTestExecutor(t *testing.T, handler http.HandlerFunc) *mongoDbAtlasExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMongoDbAtlasAdministrationExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMongoDbAtlasDigestAndActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, query, field string
		input                      map[string]any
	}{
		{"mongo_db_atlas_administration.list_projects", "/groups", "itemsPerPage=10", "projects", map[string]any{"itemsPerPage": 10}},
		{"mongo_db_atlas_administration.get_project", "/groups/proj-1", "", "project", map[string]any{"groupId": "proj-1"}},
		{"mongo_db_atlas_administration.list_clusters", "/groups/proj-1/clusters", "includeCount=true", "clusters", map[string]any{"groupId": "proj-1", "includeCount": true}},
		{"mongo_db_atlas_administration.get_cluster", "/groups/proj-1/clusters/Cluster0", "", "cluster", map[string]any{"groupId": "proj-1", "name": "Cluster0"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			authAttempts := 0
			executor := newMongoDbAtlasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s?%s, want %s?%s", r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Accept") != mongoDbAtlasAccept {
					t.Errorf("accept = %q", r.Header.Get("Accept"))
				}
				authorization := r.Header.Get("Authorization")
				if authorization == "" {
					authAttempts++
					w.Header().Set("WWW-Authenticate", `Digest realm="MMS Public API", nonce="abc123", qop="auth", opaque="op1"`)
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = io.WriteString(w, `{"detail":"unauthorized"}`)
					return
				}
				if !strings.HasPrefix(authorization, "Digest ") || !strings.Contains(authorization, `username="atlas-public"`) || !strings.Contains(authorization, "qop=auth") {
					t.Errorf("authorization = %q", authorization)
				}
				_, _ = io.WriteString(w, `{"results":[{"id":"p1","name":"Demo"}],"totalCount":1,"pageNum":1,"itemsPerPage":10}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mongoDbAtlasTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if authAttempts != 1 {
				t.Errorf("digest challenge count = %d", authAttempts)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.field] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMongoDbAtlasValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMongoDbAtlasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"detail":"denied atlas-private"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mongo_db_atlas_administration.get_cluster",
		Input:    map[string]any{"groupId": "g1"}, Credentials: mongoDbAtlasTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mongo_db_atlas_administration.list_projects", Credentials: `{"apiKey":"atlas-public"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mongo_db_atlas_administration.list_projects", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mongo_db_atlas_administration.unknown", Credentials: mongoDbAtlasTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mongo_db_atlas_administration.list_projects", Credentials: mongoDbAtlasTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "atlas-private") {
		t.Fatalf("secret leaked: %v", err)
	}
}
