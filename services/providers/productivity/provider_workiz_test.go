package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const workizTestCredentials = `{"apiKey":"workiz-secret"}`

func newWorkizTestExecutor(t *testing.T, handler http.HandlerFunc) *workizExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWorkizExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v1"
	return executor
}

func TestWorkizActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotQuery string
	executor := newWorkizTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		switch {
		case r.URL.Path == "/api/v1/workiz-secret/team/all/":
			_, _ = w.Write([]byte(`[{"id":1,"name":"Ada"}]`))
		case r.URL.Path == "/api/v1/workiz-secret/job/all/":
			_, _ = w.Write([]byte(`{"data":[{"data":{"uuid":"j1"}}]}`))
		case r.URL.Path == "/api/v1/workiz-secret/job/get/j1/":
			_, _ = w.Write([]byte(`[{"data":{"uuid":"j1"}}]`))
		case r.URL.Path == "/api/v1/workiz-secret/lead/all/":
			_, _ = w.Write([]byte(`[{"uuid":"l1"}]`))
		case r.URL.Path == "/api/v1/workiz-secret/lead/get/l1/":
			_, _ = w.Write([]byte(`[{"data":{"uuid":"l1"}}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiz.list_team_members", Credentials: workizTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["teamMembers"].([]any)) != 1 {
		t.Fatalf("list_team_members: err=%v path=%s out=%#v", err, gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiz.list_jobs", Credentials: workizTestCredentials,
		Input: map[string]any{
			"startDate": "2026-01-01", "offset": float64(2), "records": float64(10),
			"onlyOpen": true, "statuses": []any{"Open", "Scheduled"},
		},
	})
	if err != nil || !strings.Contains(gotQuery, "start_date=2026-01-01") || !strings.Contains(gotQuery, "only_open=true") ||
		!strings.Contains(gotQuery, "status=Open") || !strings.Contains(gotQuery, "status=Scheduled") ||
		out.(map[string]any)["jobs"].([]any)[0].(map[string]any)["uuid"] != "j1" {
		t.Fatalf("list_jobs: err=%v query=%s out=%#v", err, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiz.get_job", Credentials: workizTestCredentials,
		Input: map[string]any{"uuid": "j1"},
	})
	if err != nil || gotPath != "/api/v1/workiz-secret/job/get/j1/" ||
		out.(map[string]any)["job"].(map[string]any)["uuid"] != "j1" {
		t.Fatalf("get_job: err=%v path=%s out=%#v", err, gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiz.list_leads", Credentials: workizTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["leads"].([]any)) != 1 {
		t.Fatalf("list_leads: err=%v out=%#v", err, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiz.get_lead", Credentials: workizTestCredentials,
		Input: map[string]any{"uuid": "l1"},
	})
	if err != nil || gotPath != "/api/v1/workiz-secret/lead/get/l1/" ||
		out.(map[string]any)["lead"].(map[string]any)["uuid"] != "l1" {
		t.Fatalf("get_lead: err=%v path=%s out=%#v", err, gotPath, out)
	}
}

func TestWorkizValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWorkizTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid token workiz-secret"}`))
	})

	for _, action := range []string{"workiz.get_job", "workiz.get_lead"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: workizTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiz.list_team_members", Credentials: workizTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "workiz-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "workiz.list_team_members", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workiz.unknown", Credentials: workizTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
