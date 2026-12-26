package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const leigaTestCredentials = `{"apiKey":"leiga-secret"}`

func leigaWithServer(t *testing.T, handler http.HandlerFunc) *leigaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLeigaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLeigaListProjects(t *testing.T) {
	t.Parallel()

	executor := leigaWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/project/list" || r.Header.Get("accessToken") != "leiga-secret" {
			t.Errorf("path=%q header=%q", r.URL.Path, r.Header.Get("accessToken"))
		}
		if r.URL.Query().Get("pname") != "Core" {
			t.Errorf("query=%v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"code":"0","data":[{"id":7,"pkey":"CORE","pname":"Core"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leiga.list_projects", Input: map[string]any{"pname": "Core"}, Credentials: leigaTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_projects: %v", err)
	}
	payload := out.(map[string]any)
	if payload["total"] != 1 || payload["projects"].([]any)[0].(map[string]any)["pkey"] != "CORE" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestLeigaListIssues(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := leigaWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/issue/page" || r.Method != http.MethodPost {
			t.Errorf("method=%s path=%s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"code":0,"data":{"total":1,"list":[{"id":11,"issueNo":"CORE-1","summary":"Fix"}]}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leiga.list_issues",
		Input: map[string]any{
			"projectId": float64(7), "pageNumber": float64(1), "pageSize": float64(20),
			"statusTypes": []any{float64(2)},
		},
		Credentials: leigaTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_issues: %v", err)
	}
	if gotBody["projectId"] != float64(7) || gotBody["statusTypes"].([]any)[0] != float64(2) {
		t.Errorf("body = %#v", gotBody)
	}
	payload := out.(map[string]any)
	if payload["total"] != float64(1) || len(payload["issues"].([]any)) != 1 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestLeigaGetIssueByNumberAndSchema(t *testing.T) {
	t.Parallel()

	executor := leigaWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/issue/detail-by-no":
			if r.URL.Query().Get("issueNo") != "CORE-1" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"code":"0","data":{"issueNo":"CORE-1","summary":"Fix"}}`)
		case "/issue/schema":
			_, _ = io.WriteString(w, `{"code":"0","data":{"fields":[{"code":"status","name":"Status"}]}}`)
		case "/project/info":
			_, _ = io.WriteString(w, `{"code":"0","data":{"id":7,"pkey":"CORE"}}`)
		case "/project/info-by-key":
			_, _ = io.WriteString(w, `{"code":"0","data":{"id":7,"pkey":"CORE"}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{"leiga.get_issue_by_number", "leiga.get_issue_schema", "leiga.get_project", "leiga.get_project_by_key"} {
		input := map[string]any{}
		switch action {
		case "leiga.get_issue_by_number":
			input["issueNo"] = "CORE-1"
		case "leiga.get_issue_schema", "leiga.get_project":
			input["projectId"] = float64(7)
		case "leiga.get_project_by_key":
			input["projectKey"] = "CORE"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: leigaTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLeigaInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := leigaWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"secret leiga-secret leaked"}`)
	})

	for _, input := range []map[string]any{{}, {"projectId": "CORE-1"}, {"issueNo": 1}} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "leiga.get_project", Input: input, Credentials: leigaTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leiga.list_projects", Credentials: `{"apiKey":""}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leiga.list_projects", Credentials: leigaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "leiga-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}

func TestLeigaActionNotFoundAndBusinessCode(t *testing.T) {
	t.Parallel()

	executor := leigaWithServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"code":"1001","message":"denied"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leiga.unknown", Credentials: leigaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leiga.list_projects", Credentials: leigaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
