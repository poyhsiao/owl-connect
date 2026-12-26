package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const seqeraTestCredentials = `{"apiKey":"seqera-secret"}`

func newSeqeraTestExecutor(t *testing.T, handler http.HandlerFunc) *seqeraExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSeqeraExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSeqeraActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"seqera.get_current_user", http.MethodGet, "/user-info", nil, `{"user":{"id":7},"defaultWorkspaceId":3}`},
		{"seqera.list_user_workspaces", http.MethodGet, "/user/7/workspaces", map[string]any{"userId": 7}, `{"orgsAndWorkspaces":[{"orgId":1}]}`},
		{"seqera.get_workspace", http.MethodGet, "/orgs/1/workspaces/3", map[string]any{"orgId": 1, "workspaceId": 3}, `{"workspace":{"id":3}}`},
		{"seqera.list_pipelines", http.MethodGet, "/pipelines?workspaceId=3", map[string]any{"workspaceId": 3}, `{"pipelines":[{"id":9}],"totalSize":1}`},
		{"seqera.get_pipeline", http.MethodGet, "/pipelines/9", map[string]any{"pipelineId": 9}, `{"pipeline":{"id":9}}`},
		{"seqera.list_workflows", http.MethodGet, "/workflow?workspaceId=3", map[string]any{"workspaceId": 3}, `{"workflows":[{"workflowId":"w1"}],"totalSize":1,"hasMore":false}`},
		{"seqera.get_workflow", http.MethodGet, "/workflow/w1", map[string]any{"workflowId": "w1"}, `{"workflowId":"w1"}`},
		{"seqera.launch_workflow", http.MethodPost, "/workflow/launch?workspaceId=3", map[string]any{"pipeline": "nf-core/rnaseq", "workspaceId": 3}, `{"workflowId":"w2"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSeqeraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer seqera-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.method == http.MethodPost {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if launch, ok := body["launch"].(map[string]any); !ok || launch["pipeline"] != "nf-core/rnaseq" {
						t.Errorf("body = %#v", body)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: seqeraTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSeqeraValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSeqeraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"seqera-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seqera.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seqera.get_workspace", Credentials: seqeraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seqera.get_current_user", Credentials: seqeraTestCredentials})
	if err == nil || strings.Contains(err.Error(), "seqera-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seqera.unknown", Credentials: seqeraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSeqeraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seqera.get_current_user", Credentials: seqeraTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
