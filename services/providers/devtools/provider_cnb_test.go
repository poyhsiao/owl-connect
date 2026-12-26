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

const cnbTestCredentials = `{"apiKey":"cnb_secret_token"}`

func newCnbTestExecutor(t *testing.T, handler http.HandlerFunc) *CnbExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCnbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCnbRepositoryIssueAndPullActions(t *testing.T) {
	t.Parallel()

	type captured struct {
		method, path, query, auth string
		body                      map[string]any
	}
	var calls []captured
	executor := newCnbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, captured{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), body})
		switch {
		case r.URL.Path == "/user/repos":
			_, _ = io.WriteString(w, `[{"path":"team/project"}]`)
		case strings.HasSuffix(r.URL.Path, "/-/issues") && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"number":"7","title":"Bug","state":"open"}`)
		case strings.HasSuffix(r.URL.Path, "/-/issues/7/comments") && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"c1","body":"hi"}`)
		case strings.HasSuffix(r.URL.Path, "/-/pulls") && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"number":"8","title":"Fix","state":"open","is_merged":false}`)
		case strings.HasSuffix(r.URL.Path, "/-/issues") || strings.HasSuffix(r.URL.Path, "/-/pulls") ||
			strings.HasSuffix(r.URL.Path, "/-/issues/7/comments"):
			_, _ = io.WriteString(w, `[{"number":"7","title":"Bug"}]`)
		default:
			_, _ = io.WriteString(w, `{"number":"7","title":"Bug","state":"open"}`)
		}
	})

	cases := []struct {
		actionID string
		input    map[string]any
		method   string
		path     string
	}{
		{"cnb.list_repositories", map[string]any{"page": float64(2)}, http.MethodGet, "/user/repos"},
		{"cnb.get_repository", map[string]any{"repo": "team/project"}, http.MethodGet, "/team/project"},
		{"cnb.list_issues", map[string]any{"repo": "team/project", "state": "open"}, http.MethodGet, "/team/project/-/issues"},
		{"cnb.get_issue", map[string]any{"repo": "team/project", "number": "7"}, http.MethodGet, "/team/project/-/issues/7"},
		{"cnb.create_issue", map[string]any{"repo": "team/project", "title": "Bug"}, http.MethodPost, "/team/project/-/issues"},
		{"cnb.update_issue", map[string]any{"repo": "team/project", "number": "7", "state": "closed", "state_reason": "completed"}, http.MethodPatch, "/team/project/-/issues/7"},
		{"cnb.list_issue_comments", map[string]any{"repo": "team/project", "number": "7"}, http.MethodGet, "/team/project/-/issues/7/comments"},
		{"cnb.create_issue_comment", map[string]any{"repo": "team/project", "number": "7", "body": "hi"}, http.MethodPost, "/team/project/-/issues/7/comments"},
		{"cnb.list_pull_requests", map[string]any{"repo": "team/project"}, http.MethodGet, "/team/project/-/pulls"},
		{"cnb.get_pull_request", map[string]any{"repo": "team/project", "number": "8"}, http.MethodGet, "/team/project/-/pulls/8"},
		{"cnb.create_pull_request", map[string]any{"repo": "team/project", "title": "Fix", "head": "f", "base": "main"}, http.MethodPost, "/team/project/-/pulls"},
		{"cnb.update_pull_request", map[string]any{"repo": "team/project", "number": "8", "title": "Fix v2"}, http.MethodPatch, "/team/project/-/pulls/8"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: cnbTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out == nil {
			t.Fatalf("%s returned nil", tc.actionID)
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("calls = %d, want %d", len(calls), len(cases))
	}
	for i, tc := range cases {
		if calls[i].method != tc.method || calls[i].path != tc.path || calls[i].auth != "Bearer cnb_secret_token" {
			t.Fatalf("call %d (%s) = %s %s auth %q", i, tc.actionID, calls[i].method, calls[i].path, calls[i].auth)
		}
	}
	if calls[0].query != "page=2&page_size=10&role=Guest" {
		t.Fatalf("list_repositories query = %q", calls[0].query)
	}
	if calls[4].body["title"] != "Bug" {
		t.Fatalf("create_issue body = %#v", calls[4].body)
	}
}

func TestCnbBuildActionsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newCnbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/team/project/-/build/logs":
			_, _ = io.WriteString(w, `{"builds":[],"total":0,"timestamp":1}`)
		case "/team/project/-/build/status/42":
			_, _ = io.WriteString(w, `{"status":"success","pipelinesStatus":{}}`)
		case "/team/fail":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"errcode":123,"errmsg":"invalid token cnb_secret_token"}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"errmsg":"rate limit"}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cnb.list_builds", Input: map[string]any{"repo": "team/project"}, Credentials: cnbTestCredentials,
	})
	if err != nil || out.(map[string]any)["total"] != float64(0) {
		t.Fatalf("list_builds = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cnb.get_build_status", Input: map[string]any{"repo": "team/project", "sn": "42"}, Credentials: cnbTestCredentials,
	})
	if err != nil || out.(map[string]any)["status"] != "success" {
		t.Fatalf("get_build_status = %#v, %v", out, err)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "cnb.get_repository", Input: map[string]any{"repo": "team/project"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, input := range []map[string]any{
		{"repo": "onlyone"},
		{"repo": "a/../b"},
		{"repo": "team/project", "number": "../7"},
		{"repo": "team/project", "number": "7", "state": "closed", "state_reason": "reopened"},
	} {
		action := "cnb.get_repository"
		if _, ok := input["state"]; ok {
			action = "cnb.update_issue"
		} else if _, ok := input["number"]; ok {
			action = "cnb.get_issue"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: cnbTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cnb.get_repository", Input: map[string]any{"repo": "team/fail"}, Credentials: cnbTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cnb_secret_token") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cnb.get_repository", Input: map[string]any{"repo": "team/project"}, Credentials: cnbTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
