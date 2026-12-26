package devtools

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

const codemagicTestCredentials = `{"apiKey":"cm_secret"}`

func newCodemagicTestExecutor(t *testing.T, handler http.HandlerFunc) *CodemagicExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCodemagicExecutor()
	executor.client, executor.baseURL, executor.legacyBaseURL = server.Client(), server.URL, server.URL

	return executor
}

func TestCodemagicActions(t *testing.T) {
	t.Parallel()

	type captured struct {
		method, uri, auth string
		body              map[string]any
	}
	var calls []captured
	executor := newCodemagicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, captured{r.Method, r.URL.RequestURI(), r.Header.Get("x-auth-token"), body})
		switch {
		case r.URL.Path == "/builds":
			_, _ = io.WriteString(w, `{"buildId":"b1"}`)
		case strings.HasSuffix(r.URL.Path, "/cancel"):
			w.WriteHeader(http.StatusAlreadyReported)
		case r.URL.Path == "/api/v3/builds/b1" || r.URL.Path == "/api/v3/user":
			_, _ = io.WriteString(w, `{"data":{"id":"b1"}}`)
		case strings.HasSuffix(r.URL.Path, "/builds"):
			_, _ = io.WriteString(w, `{"data":[{"buildId":"b1"}],"page_size":10,"cursor":"c1"}`)
		default:
			_, _ = io.WriteString(w, `{"data":[{"_id":"item"}],"page_size":10,"current_page":1,"total_pages":1}`)
		}
	})

	cases := []struct {
		actionID string
		input    map[string]any
		method   string
		uri      string
	}{
		{"codemagic.get_current_user", nil, http.MethodGet, "/api/v3/user"},
		{"codemagic.list_user_teams", map[string]any{"page": float64(2)}, http.MethodGet, "/api/v3/user/teams?page=2"},
		{"codemagic.list_user_apps", nil, http.MethodGet, "/api/v3/user/apps"},
		{"codemagic.list_team_apps", map[string]any{"team_id": "t1", "id": []any{"a1", "a2"}}, http.MethodGet, "/api/v3/teams/t1/apps?id=a1&id=a2"},
		{"codemagic.list_team_builds", map[string]any{"team_id": "t1", "branch": "main"}, http.MethodGet, "/api/v3/teams/t1/builds?branch=main"},
		{"codemagic.get_build", map[string]any{"build_id": "b1"}, http.MethodGet, "/api/v3/builds/b1"},
		{"codemagic.create_build", map[string]any{"appId": "a1", "workflowId": "w1", "branch": "main"}, http.MethodPost, "/builds"},
		{"codemagic.cancel_build", map[string]any{"build_id": "b1"}, http.MethodPost, "/builds/b1/cancel"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: codemagicTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out == nil {
			t.Fatalf("%s returned nil", tc.actionID)
		}
		if tc.actionID == "codemagic.cancel_build" && out.(map[string]any)["already_finished"] != true {
			t.Fatalf("cancel_build output = %#v", out)
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("calls = %d, want %d", len(calls), len(cases))
	}
	for i, tc := range cases {
		if calls[i].method != tc.method || calls[i].uri != tc.uri || calls[i].auth != "cm_secret" {
			t.Fatalf("call %d (%s) = %s %s auth %q", i, tc.actionID, calls[i].method, calls[i].uri, calls[i].auth)
		}
	}
	if calls[6].body["workflowId"] != "w1" {
		t.Fatalf("create_build body = %#v", calls[6].body)
	}
}

func TestCodemagicErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCodemagicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/user":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad cm_secret"}`)
		case "/api/v3/user/apps":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "codemagic.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codemagic.create_build", Input: map[string]any{"appId": "a1", "workflowId": "w1"}, Credentials: codemagicTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codemagic.get_build", Input: map[string]any{}, Credentials: codemagicTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codemagic.get_current_user", Credentials: codemagicTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cm_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codemagic.get_build", Input: map[string]any{"build_id": "b1"}, Credentials: codemagicTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codemagic.list_user_apps", Credentials: codemagicTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
