package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const talentlmsTestCredentials = `{"apiKey":"tl-secret","domain":"samples"}`

func newTalentlmsTestExecutor(t *testing.T, handler http.HandlerFunc) *talentlmsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTalentlmsExecutor()
	executor.client, executor.baseURL, executor.overrideBaseURL = server.Client(), server.URL, true
	return executor
}

func TestTalentlmsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "talentlms.health_check", method: http.MethodGet, wantPath: "/health", response: `{"status":"ok"}`},
		{action: "talentlms.list_users", input: map[string]any{"pageNumber": 2, "pageSize": 10}, method: http.MethodGet, wantPath: "/users?page%5Bnumber%5D=2&page%5Bsize%5D=10", response: `{"data":[{"id":1}]}`},
		{action: "talentlms.get_user", input: map[string]any{"userId": "1"}, method: http.MethodGet, wantPath: "/users/1", response: `{"data":{"id":1}}`},
		{action: "talentlms.create_user", input: map[string]any{"email": "a@b.com", "firstName": "A", "lastName": "B", "login": "ab", "password": "secret"}, method: http.MethodPost, wantPath: "/users", response: `{"data":{"id":1}}`},
		{action: "talentlms.update_user", input: map[string]any{"userId": "1", "firstName": "C"}, method: http.MethodPatch, wantPath: "/users/1", response: `{"data":{"id":1}}`},
		{action: "talentlms.delete_user", input: map[string]any{"userId": "1"}, method: http.MethodDelete, wantPath: "/users/1", response: ``},
		{action: "talentlms.list_courses", method: http.MethodGet, wantPath: "/courses", response: `{"data":[]}`},
		{action: "talentlms.get_course", input: map[string]any{"courseId": "2"}, method: http.MethodGet, wantPath: "/courses/2", response: `{"id":2}`},
		{action: "talentlms.list_groups", method: http.MethodGet, wantPath: "/groups", response: `{"data":[]}`},
		{action: "talentlms.get_group", input: map[string]any{"groupId": "3"}, method: http.MethodGet, wantPath: "/groups/3", response: `{"id":3}`},
		{action: "talentlms.list_branches", method: http.MethodGet, wantPath: "/branches", response: `{"data":[]}`},
		{action: "talentlms.get_branch", input: map[string]any{"branchId": "4"}, method: http.MethodGet, wantPath: "/branches/4", response: `{"id":4}`},
		{action: "talentlms.list_categories", method: http.MethodGet, wantPath: "/categories", response: `{"data":[]}`},
		{action: "talentlms.get_category", input: map[string]any{"categoryId": "5"}, method: http.MethodGet, wantPath: "/categories/5", response: `{"id":5}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTalentlmsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.wantPath)
				}
				if got := r.Header.Get("X-Api-Key"); got != "tl-secret" {
					t.Errorf("X-Api-Key = %q", got)
				}
				if got := r.Header.Get("X-Api-Version"); got != talentlmsAPIVersion {
					t.Errorf("X-Api-Version = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: talentlmsTestCredentials, Input: tc.input,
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

func TestTalentlmsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTalentlmsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tl-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "talentlms.health_check", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "talentlms.get_user", Credentials: talentlmsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "talentlms.create_user", Credentials: talentlmsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "talentlms.health_check", Credentials: talentlmsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tl-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "talentlms.unknown", Credentials: talentlmsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
