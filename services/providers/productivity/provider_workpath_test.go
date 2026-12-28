package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const workpathTestCredentials = `{"apiKey":"workpath-secret"}`

func newWorkpathTestExecutor(t *testing.T, handler http.HandlerFunc) *workpathExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWorkpathExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWorkpathActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newWorkpathTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		w.Header().Set("Pagination-Page", "2")
		w.Header().Set("Pagination-Item-Count", "7")
		switch {
		case r.URL.Path == "/goals":
			_, _ = w.Write([]byte(`[{"id":1}]`))
		case r.URL.Path == "/goals/1":
			_, _ = w.Write([]byte(`{"id":1,"title":"Goal"}`))
		case r.URL.Path == "/goals/1/key_results":
			_, _ = w.Write([]byte(`[{"id":2}]`))
		case r.URL.Path == "/key_results/2":
			_, _ = w.Write([]byte(`{"id":2,"title":"KR"}`))
		case r.URL.Path == "/users":
			_, _ = w.Write([]byte(`[{"id":3}]`))
		case r.URL.Path == "/users/3":
			_, _ = w.Write([]byte(`{"id":3,"name":"Ada"}`))
		case r.URL.Path == "/teams":
			_, _ = w.Write([]byte(`[{"id":4}]`))
		case r.URL.Path == "/teams/4":
			_, _ = w.Write([]byte(`{"id":4,"name":"Team"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	checks := []struct {
		action, path, key string
		input             map[string]any
		list              bool
	}{
		{"workpath.list_goals", "/goals", "goals", map[string]any{"page": float64(2), "startDate": "2026-01-01", "endDate": "2026-02-01"}, true},
		{"workpath.get_goal", "/goals/1", "goal", map[string]any{"id": float64(1)}, false},
		{"workpath.list_goal_key_results", "/goals/1/key_results", "keyResults", map[string]any{"goalId": float64(1)}, false},
		{"workpath.get_goal_key_result", "/key_results/2", "keyResult", map[string]any{"id": float64(2)}, false},
		{"workpath.list_users", "/users", "users", map[string]any{"page": float64(1)}, true},
		{"workpath.get_user", "/users/3", "user", map[string]any{"id": float64(3)}, false},
		{"workpath.list_teams", "/teams", "teams", map[string]any{}, true},
		{"workpath.get_team", "/teams/4", "team", map[string]any{"id": float64(4)}, false},
	}
	for _, check := range checks {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: check.action, Input: check.input, Credentials: workpathTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", check.action, err)
		}
		if gotPath != check.path || gotAuth != "Bearer workpath-secret" || out.(map[string]any)[check.key] == nil {
			t.Fatalf("%s: path=%s auth=%s out=%#v", check.action, gotPath, gotAuth, out)
		}
		if check.list {
			pagination := out.(map[string]any)["pagination"].(map[string]any)
			if pagination["page"] != 2 || pagination["itemCount"] != 7 {
				t.Fatalf("%s: pagination=%#v", check.action, pagination)
			}
		}
		if check.action == "workpath.list_goals" && (!strings.Contains(gotQuery, "start_date=2026-01-01") ||
			!strings.Contains(gotQuery, "end_date=2026-02-01")) {
			t.Fatalf("list_goals query=%s", gotQuery)
		}
	}
}

func TestWorkpathValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWorkpathTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid workpath-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workpath.get_goal", Input: map[string]any{"id": float64(0)}, Credentials: workpathTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workpath.list_goal_key_results", Credentials: workpathTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workpath.list_goals", Input: map[string]any{"startDate": "2026-01-01"},
		Credentials: workpathTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workpath.list_users", Input: map[string]any{"page": float64(0)},
		Credentials: workpathTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workpath.list_teams", Credentials: workpathTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "workpath-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "workpath.list_teams", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workpath.unknown", Credentials: workpathTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
