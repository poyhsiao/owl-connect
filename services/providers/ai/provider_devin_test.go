package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const devinTestCredentials = `{"apiKey":"cog-secret"}`

func newDevinTestExecutor(t *testing.T, handler http.HandlerFunc) *devinExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &devinExecutor{client: server.Client(), baseURL: server.URL}
}

func TestDevinGetSelf(t *testing.T) {
	t.Parallel()

	executor := newDevinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v3/self" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer cog-secret" {
			t.Errorf("Authorization = %q", got)
		}
		_, _ = io.WriteString(w, `{"principal_type":"service_user","service_user_id":"su-1","org_id":"org-1","service_user_name":"Bot"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "devin.get_self",
		Credentials: devinTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_self: %v", err)
	}
	self := out.(map[string]any)
	if self["id"] != "su-1" || self["principalType"] != "service_user" || self["orgId"] != "org-1" {
		t.Errorf("self = %#v", self)
	}
}

func TestDevinSessionActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		action     string
		input      map[string]any
		method     string
		path       string
		wantQuery  string
		wantBody   string
		wantStatus int
	}{
		{
			name:      "create_session",
			action:    "devin.create_session",
			input:     map[string]any{"orgId": "org-1", "prompt": "fix tests", "devinId": "devin-1", "devinMode": "fast"},
			method:    http.MethodPost,
			path:      "/v3/organizations/org-1/sessions",
			wantQuery: "devin_id=devin-1",
			wantBody:  `"devin_mode":"fast"`,
		},
		{
			name:      "list_sessions",
			action:    "devin.list_sessions",
			input:     map[string]any{"orgId": "org-1", "first": 10, "tags": []any{"ci", "fix"}},
			method:    http.MethodGet,
			path:      "/v3/organizations/org-1/sessions",
			wantQuery: "first=10&tags=ci&tags=fix",
		},
		{
			name:   "get_session",
			action: "devin.get_session",
			input:  map[string]any{"orgId": "org-1", "devinId": "devin-1"},
			method: http.MethodGet,
			path:   "/v3/organizations/org-1/sessions/devin-1",
		},
		{
			name:     "send_message",
			action:   "devin.send_message",
			input:    map[string]any{"orgId": "org-1", "devinId": "devin-1", "message": "continue"},
			method:   http.MethodPost,
			path:     "/v3/organizations/org-1/sessions/devin-1/messages",
			wantBody: `"message":"continue"`,
		},
		{
			name:      "terminate_session",
			action:    "devin.terminate_session",
			input:     map[string]any{"orgId": "org-1", "devinId": "devin-1", "archive": true},
			method:    http.MethodDelete,
			path:      "/v3/organizations/org-1/sessions/devin-1",
			wantQuery: "archive=true",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDevinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if got := r.URL.RawQuery; got != test.wantQuery {
					t.Errorf("query = %q, want %q", got, test.wantQuery)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, `{"session_id":"devin-1","items":[],"has_next_page":false,"end_cursor":null}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: devinTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)["raw"]; !ok {
				t.Errorf("output = %#v, want raw", out)
			}
		})
	}
}

func TestDevinValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDevinTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"detail":[{"msg":"denied for cog-secret"}]}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "devin.list_sessions",
		Credentials: devinTestCredentials,
		Input:       map[string]any{"orgId": "org-1"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "cog-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	for _, input := range []map[string]any{{}, {"orgId": "org-1"}, {"orgId": "org-1", "devinId": "devin-1"}} {
		action := "devin.list_sessions"
		if _, ok := input["devinId"]; ok {
			action = "devin.send_message"
		} else if len(input) == 1 {
			action = "devin.create_session"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: devinTestCredentials, Input: input,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "devin.get_self", Credentials: `{"apiKey":""}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
