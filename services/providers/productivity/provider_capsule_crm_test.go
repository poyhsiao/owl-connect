package productivity

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func capsuleCRMTestExecutor(t *testing.T, handler http.HandlerFunc) *capsuleCRMExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCapsuleCRMExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func capsuleCRMExecute(executor *capsuleCRMExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestCapsuleCRMExecutorListParties(t *testing.T) {
	t.Parallel()
	executor := capsuleCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/parties" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("embed") != "tags,fields" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("X-Pagination-Page", "2")
		w.Header().Set("X-Pagination-Total-Records", "30")
		w.Header().Set("Link", `<https://api.capsulecrm.com/api/v2/parties?page=3>; rel="next"`)
		_, _ = io.WriteString(w, `{"parties":[{"id":1,"name":"Acme"}]}`)
	})

	out, err := capsuleCRMExecute(executor, "capsule_crm.list_parties", map[string]any{"page": 2, "embed": []any{"tags", "fields"}}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	parties, _ := result["parties"].([]any)
	if len(parties) != 1 {
		t.Fatalf("parties = %#v", result["parties"])
	}
	pagination, _ := result["pagination"].(map[string]any)
	if pagination["page"] != 2 || pagination["totalRecords"] != 30 || pagination["nextUrl"] != "https://api.capsulecrm.com/api/v2/parties?page=3" {
		t.Fatalf("pagination = %#v", pagination)
	}
}

func TestCapsuleCRMExecutorCreateTask(t *testing.T) {
	t.Parallel()
	executor := capsuleCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/tasks" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"task":{"id":9,"description":"Call"}}`)
	})

	out, err := capsuleCRMExecute(executor, "capsule_crm.create_task", map[string]any{"task": map[string]any{"description": "Call"}}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	task, _ := result["task"].(map[string]any)
	if task["id"] != float64(9) {
		t.Fatalf("task = %#v", task)
	}
}

func TestCapsuleCRMExecutorDeleteParty(t *testing.T) {
	t.Parallel()
	executor := capsuleCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/parties/5" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	out, err := capsuleCRMExecute(executor, "capsule_crm.delete_party", map[string]any{"id": 5}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["deleted"] != true {
		t.Fatalf("result = %#v", result)
	}
}

func TestCapsuleCRMExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := capsuleCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"capsule_crm.get_party", map[string]any{}},
		{"capsule_crm.update_party", map[string]any{"id": 1}},
		{"capsule_crm.create_opportunity", map[string]any{}},
		{"capsule_crm.list_pipeline_milestones", map[string]any{}},
	} {
		_, err := capsuleCRMExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := capsuleCRMExecute(executor, "capsule_crm.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCapsuleCRMExecutorUpstreamError(t *testing.T) {
	t.Parallel()
	executor := capsuleCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"boom"}`)
	})

	_, err := capsuleCRMExecute(executor, "capsule_crm.list_users", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestCapsuleCRMExecutorCredentialError(t *testing.T) {
	t.Parallel()
	executor := capsuleCRMTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", `{}`, `{"apiKey":" "}`, `not-json`} {
		_, err := capsuleCRMExecute(executor, "capsule_crm.list_users", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
