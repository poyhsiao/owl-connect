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

const cockroachLabsTestCredentials = `{"apiKey":"crdb_secret"}`

func newCockroachLabsTestExecutor(t *testing.T, handler http.HandlerFunc) *CockroachLabsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCockroachLabsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCockroachLabsReadActions(t *testing.T) {
	t.Parallel()

	var paths []string
	var gotVersion, gotAuth string
	executor := newCockroachLabsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		gotVersion, gotAuth = r.Header.Get("cc-version"), r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"clusters":[{"id":"c1"}],"regions":[{"name":"us-east-1"}],"nodes":[{"id":"n1"}],"databases":[{"name":"defaultdb"}],"users":[{"name":"root"}],"pagination":{"next_page":"2"}}`)
	})

	cases := []struct {
		actionID string
		input    map[string]any
		wantKey  string
	}{
		{"cockroach_labs.get_organization", nil, "organization"},
		{"cockroach_labs.list_clusters", map[string]any{"limit": float64(10), "showInactive": false}, "clusters"},
		{"cockroach_labs.get_cluster", map[string]any{"clusterId": "c1"}, "cluster"},
		{"cockroach_labs.list_available_regions", map[string]any{"provider": "AWS"}, "regions"},
		{"cockroach_labs.list_cluster_nodes", map[string]any{"clusterId": "c1", "regionName": "us-east-1"}, "nodes"},
		{"cockroach_labs.list_databases", map[string]any{"clusterId": "c1"}, "databases"},
		{"cockroach_labs.list_sql_users", map[string]any{"clusterId": "c1"}, "users"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: cockroachLabsTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out.(map[string]any)[tc.wantKey] == nil {
			t.Fatalf("%s output = %#v", tc.actionID, out)
		}
	}
	if gotVersion != "2024-09-16" || gotAuth != "Bearer crdb_secret" {
		t.Fatalf("headers = cc-version %q auth %q", gotVersion, gotAuth)
	}
	if !strings.Contains(paths[1], "pagination.limit=10") || !strings.Contains(paths[4], "region_name=us-east-1") {
		t.Fatalf("paths = %#v", paths)
	}
	if paths[2] != "/api/v1/clusters/c1" || paths[6] != "/api/v1/clusters/c1/sql-users" {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestCockroachLabsErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCockroachLabsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/clusters/bad":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"invalid crdb_secret"}`)
		case "/api/v1/organization":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":"slow down"}`)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	})

	for _, credentials := range []string{"", "bad json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "cockroach_labs.get_organization", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cockroach_labs.get_cluster", Input: map[string]any{}, Credentials: cockroachLabsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cockroach_labs.get_cluster", Input: map[string]any{"clusterId": "bad"}, Credentials: cockroachLabsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "crdb_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cockroach_labs.get_organization", Credentials: cockroachLabsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
