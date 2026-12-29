package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestLatticeExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, authorization string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")}
		w.Header().Set("content-type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/user") || strings.HasPrefix(r.URL.Path, "/v1/department/") || strings.HasPrefix(r.URL.Path, "/v1/goal/"):
			_, _ = io.WriteString(w, `{"id":"x1","name":"Example"}`)
		default:
			_, _ = io.WriteString(w, `{"data":[{"id":"x1"}],"hasMore":true,"endingCursor":"cur-1"}`)
		}
	})
	executor := NewLatticeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"lat-secret","dataResidency":"emea"}`

	for _, tc := range []struct {
		action, path, query, key string
		input                    map[string]any
	}{
		{"lattice.get_current_user", "/v1/me", "", "user", nil},
		{"lattice.list_users", "/v1/users", "limit=10&startingAfter=cur-0&status=active", "users", map[string]any{"limit": float64(10), "startingAfter": "cur-0", "status": "active"}},
		{"lattice.get_user", "/v1/user/u1", "", "user", map[string]any{"userId": "u1"}},
		{"lattice.list_departments", "/v1/departments", "", "departments", nil},
		{"lattice.get_department", "/v1/department/d1", "", "department", map[string]any{"departmentId": "d1"}},
		{"lattice.list_tags", "/v1/tags", "", "tags", nil},
		{"lattice.list_goals", "/v1/goals", "state=active", "goals", map[string]any{"state": "active"}},
		{"lattice.get_goal", "/v1/goal/g1", "", "goal", map[string]any{"goalId": "g1"}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != http.MethodGet || last.path != tc.path || last.query != tc.query || last.authorization != "Bearer lat-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"lattice.get_user", nil},
		{"lattice.get_department", nil},
		{"lattice.get_goal", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "lattice.list_users"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lattice.list_users", Credentials: `{"apiKey":"lat-secret","dataResidency":"invalid"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lattice.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad lat-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lattice.list_users", Credentials: credentials,
	})
	if err == nil || strings.Contains(err.Error(), "lat-secret") {
		t.Fatalf("expected redacted error, got %v", err)
	}
}
