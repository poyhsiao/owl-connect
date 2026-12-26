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

const smarthrTestCredentials = `{"apiKey":"smarthr-secret","subdomain":"acme","environment":"sandbox"}`

func newSmarthrTestExecutor(t *testing.T, handler http.HandlerFunc) *smarthrExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSmarthrExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSmarthrActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantKey    string
		body       map[string]any
		response   string
	}{
		{action: "smarthr.list_employees", input: map[string]any{"employmentStatus": "employed", "departmentIds": []any{"d1", "d2"}},
			wantPath: "/v1/crews", wantKey: "employees", response: `[{"id":"e1"}]`},
		{action: "smarthr.list_companies", wantPath: "/v1/companies", wantKey: "companies", response: `[{"id":"c1"}]`},
		{action: "smarthr.get_employee", input: map[string]any{"employeeId": "e1"}, wantPath: "/v1/crews/e1", wantKey: "employee", response: `{"id":"e1"}`},
		{action: "smarthr.get_user", input: map[string]any{"userId": "u1"}, wantPath: "/v1/users/u1", wantKey: "user", response: `{"id":"u1"}`},
		{action: "smarthr.create_grade", input: map[string]any{"name": "G1", "rank": 1}, wantMethod: http.MethodPost,
			wantPath: "/v1/grades", wantKey: "grade", body: map[string]any{"name": "G1", "rank": float64(1)}, response: `{"id":"g1"}`},
		{action: "smarthr.delete_grade", input: map[string]any{"gradeId": "g1"}, wantMethod: http.MethodDelete,
			wantPath: "/v1/grades/g1", wantKey: "deleted", response: ``},
		{action: "smarthr.create_employee", input: map[string]any{"employee": map[string]any{"emp_code": "001"}},
			wantMethod: http.MethodPost, wantPath: "/v1/crews", wantKey: "employee", body: map[string]any{"emp_code": "001"}, response: `{"id":"e1"}`},
		{action: "smarthr.update_employee", input: map[string]any{"employeeId": "e1", "employee": map[string]any{"last_name": "Lin"}},
			wantMethod: http.MethodPatch, wantPath: "/v1/crews/e1", wantKey: "employee", response: `{"id":"e1"}`},
		{action: "smarthr.delete_employee", input: map[string]any{"employeeId": "e1"}, wantMethod: http.MethodDelete,
			wantPath: "/v1/crews/e1", wantKey: "deleted", response: ``},
		{action: "smarthr.invite_employee", input: map[string]any{"employeeId": "e1", "inviterUserId": "u1"},
			wantMethod: http.MethodPut, wantPath: "/v1/crews/e1/invite", wantKey: "invited", response: ``},
		{action: "smarthr.clear_employee_departments", input: map[string]any{"employeeId": "e1"},
			wantMethod: http.MethodDelete, wantPath: "/v1/crews/e1/departments", wantKey: "cleared", response: ``},
		{action: "smarthr.discontinue_department", input: map[string]any{"departmentId": "d1", "discontinuedDate": "2026-01-01"},
			wantMethod: http.MethodPost, wantPath: "/v1/departments/d1/discontinue", wantKey: "discontinued", response: ``},
		{action: "smarthr.create_department", input: map[string]any{"name": "Eng"},
			wantMethod: http.MethodPost, wantPath: "/v1/departments", wantKey: "department", response: `{"id":"d1"}`},
		{action: "smarthr.update_department", input: map[string]any{"departmentId": "d1", "name": "Ops"},
			wantMethod: http.MethodPatch, wantPath: "/v1/departments/d1", wantKey: "department", response: `{"id":"d1"}`},
		{action: "smarthr.replace_department", input: map[string]any{"departmentId": "d1", "name": "Ops"},
			wantMethod: http.MethodPut, wantPath: "/v1/departments/d1", wantKey: "department", response: `{"id":"d1"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newSmarthrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer smarthr-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "smarthr.list_employees" {
					if got := r.URL.Query().Get("emp_status"); got != "employed" {
						t.Errorf("emp_status = %q", got)
					}
					if got := r.URL.Query().Get("department_id"); got != "d1,d2" {
						t.Errorf("department_id = %q", got)
					}
					w.Header().Set("x-total-count", "42")
					w.Header().Set("link", `<https://acme.daruma.space/api/v1/crews?page=2>; rel="next"`)
				}
				if tc.body != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.body {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: smarthrTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
			if tc.action == "smarthr.list_employees" {
				if result["totalCount"] != 42 || result["nextPage"] != 2 {
					t.Fatalf("pagination = %#v", result)
				}
			}
		})
	}
}

func TestSmarthrValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSmarthrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid smarthr-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smarthr.list_employees", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smarthr.list_employees", Credentials: `{"apiKey":"k","subdomain":"https://evil.example"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smarthr.get_employee", Credentials: smarthrTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smarthr.create_employee", Credentials: smarthrTestCredentials, Input: map[string]any{}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smarthr.unknown", Credentials: smarthrTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smarthr.list_employees", Credentials: smarthrTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "smarthr-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSmarthrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smarthr.list_employees", Credentials: smarthrTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
