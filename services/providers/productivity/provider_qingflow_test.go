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

const qingflowTestCredentials = `{"apiKey":"qingflow-secret"}`

func newQingflowTestExecutor(t *testing.T, handler http.HandlerFunc) *qingflowExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQingflowExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQingflowActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "qingflow.list_apps", wantPath: "/app"},
		{action: "qingflow.get_form", input: map[string]any{"appKey": "APP"}, wantPath: "/app/APP/form"},
		{action: "qingflow.list_records", input: map[string]any{"appKey": "APP"}, wantMethod: http.MethodPost, wantPath: "/app/APP/apply/filter"},
		{action: "qingflow.get_record", input: map[string]any{"appKey": "APP", "applyId": 5}, wantPath: "/APP/apply/5"},
		{action: "qingflow.create_record", input: map[string]any{"appKey": "APP", "answers": map[string]any{"q1": "a"}}, wantMethod: http.MethodPost, wantPath: "/app/APP/apply"},
		{action: "qingflow.update_record", input: map[string]any{"appKey": "APP", "applyId": 5, "answers": map[string]any{"q1": "b"}}, wantMethod: http.MethodPost, wantPath: "/APP/apply/5"},
		{action: "qingflow.get_operation_result", input: map[string]any{"requestId": "req-1"}, wantPath: "/operation/req-1"},
		{action: "qingflow.list_members", wantPath: "/user"},
		{action: "qingflow.get_member", input: map[string]any{"userId": "u1"}, wantPath: "/user/u1"},
		{action: "qingflow.find_members", input: map[string]any{"email": "a@b.com"}, wantPath: "/user/getId"},
		{action: "qingflow.list_departments", wantPath: "/department"},
		{action: "qingflow.get_department", input: map[string]any{"departmentId": "d1"}, wantPath: "/department/d1"},
		{action: "qingflow.list_roles", wantPath: "/role"},
		{action: "qingflow.list_record_comments", input: map[string]any{"appKey": "APP", "applyId": 5}, wantPath: "/APP/apply/5/comment"},
		{action: "qingflow.add_record_comment", input: map[string]any{"appKey": "APP", "applyId": 5, "message": "hi"}, wantMethod: http.MethodPost, wantPath: "/APP/apply/5/comment", wantBody: map[string]any{"commentMsg": "hi"}},
		{action: "qingflow.list_workflow_logs", input: map[string]any{"appKey": "APP", "applyId": 5}, wantPath: "/APP/5/workflowNodeRecord"},
		{action: "qingflow.list_record_change_logs", input: map[string]any{"appKey": "APP", "applyId": 5}, wantMethod: http.MethodPost, wantPath: "/APP/5/rowrecord/log"},
		{action: "qingflow.process_record", input: map[string]any{"appKey": "APP", "applyId": 5, "decision": "approve"}, wantMethod: http.MethodPost, wantPath: "/APP/5/audit", wantBody: map[string]any{"auditResult": "2"}},
		{action: "qingflow.urge_record", input: map[string]any{"appKey": "APP", "applyId": 5}, wantMethod: http.MethodPost, wantPath: "/APP/apply/5/urge"},
		{action: "qingflow.reassign_record", input: map[string]any{"appKey": "APP", "applyId": 5, "reassignments": []any{map[string]any{"auditNodeId": 1, "userIds": []any{"u1"}}}}, wantMethod: http.MethodPost, wantPath: "/APP/apply/5/reassign"},
		{action: "qingflow.rollback_record", input: map[string]any{"appKey": "APP", "applyId": 5}, wantMethod: http.MethodPost, wantPath: "/APP/5/audit/rollback"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newQingflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("accessToken"); got != "qingflow-secret" {
					t.Errorf("accessToken = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				var result any = map[string]any{"result": []any{map[string]any{"id": 1}}, "pageNum": 1, "pageSize": 50, "pageAmount": 1, "resultAmount": 1}
				switch tc.action {
				case "qingflow.list_apps", "qingflow.list_departments", "qingflow.list_roles", "qingflow.find_members":
					result = map[string]any{"appList": []any{map[string]any{"id": 1}}, "department": []any{}, "role": []any{}}
					if tc.action == "qingflow.find_members" {
						result = []any{map[string]any{"userId": "u1"}}
					}
				case "qingflow.create_record", "qingflow.update_record":
					result = map[string]any{"requestId": "req-1", "applyId": 5}
				case "qingflow.urge_record", "qingflow.reassign_record":
					result = map[string]any{"applyId": 5}
				case "qingflow.process_record", "qingflow.rollback_record":
					result = true
				case "qingflow.get_form":
					_, _ = w.Write([]byte(`{"errCode":0,"result":{"id":1},"questionRelations":[]}`))
					return
				case "qingflow.get_operation_result":
					_, _ = w.Write([]byte(`{"errCode":0,"result":{"status":"done"}}`))
					return
				case "qingflow.add_record_comment":
					result = map[string]any{"id": 7, "commentMsg": "hi"}
				}
				payload, _ := json.Marshal(map[string]any{"errCode": 0, "errMsg": "", "result": result})
				_, _ = w.Write(payload)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: qingflowTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestQingflowValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQingflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errCode":49300,"errMsg":"qingflow-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qingflow.list_apps", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qingflow.list_apps", Credentials: qingflowTestCredentials, Input: map[string]any{"favoritesOnly": true}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qingflow.find_members", Credentials: qingflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qingflow.process_record", Credentials: qingflowTestCredentials, Input: map[string]any{"appKey": "A", "applyId": 1, "decision": "submit", "answers": map[string]any{"q": 1}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qingflow.list_apps", Credentials: qingflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "qingflow-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qingflow.unknown", Credentials: qingflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQingflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errCode":49301,"errMsg":"daily limit reached"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qingflow.list_apps", Credentials: qingflowTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
