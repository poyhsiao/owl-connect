package devtools

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGiteaTestExecutor(t *testing.T, handler http.HandlerFunc) (*giteaExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGiteaExecutor()
	executor.client = server.Client()
	return executor, `{"apiKey":"test-key","baseUrl":"` + server.URL + `/api/v1"}`
}

func TestGiteaActions(t *testing.T) {
	t.Parallel()

	var gotAuth, gotMethod, gotPath, gotQuery, gotBody string
	executor, credentials := newGiteaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotMethod, gotPath, gotQuery = r.Header.Get("Authorization"), r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		switch {
		case strings.HasSuffix(r.URL.Path, "/merge") && r.Method == http.MethodGet:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte(`{"id":1,"login":"alice"}`))
		}
	})

	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "gitea.create_issue",
		Input:       map[string]any{"owner": "org/name", "repo": "my repo", "title": "Fix it", "labelIds": []any{float64(2)}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_issue: %v", err)
	}
	if gotAuth != "token test-key" || gotMethod != http.MethodPost || gotPath != "/api/v1/repos/org%2Fname/my%20repo/issues" {
		t.Fatalf("auth=%q method=%q path=%q", gotAuth, gotMethod, gotPath)
	}
	if gotBody != `{"labels":[2],"title":"Fix it"}` {
		t.Fatalf("body = %s", gotBody)
	}
	if out.(map[string]any)["login"] != "alice" {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "gitea.create_file",
		Input:       map[string]any{"owner": "org", "repo": "repo", "filePath": "docs/read me.md", "content": "hello", "authorName": "Alice"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_file: %v", err)
	}
	if gotPath != "/api/v1/repos/org/repo/contents/docs/read%20me.md" {
		t.Fatalf("path = %q", gotPath)
	}
	if !strings.Contains(gotBody, `"content":"`+base64.StdEncoding.EncodeToString([]byte("hello"))+`"`) ||
		!strings.Contains(gotBody, `"author":{"name":"Alice"}`) {
		t.Fatalf("body = %s", gotBody)
	}

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "gitea.list_repository_issues",
		Input:       map[string]any{"owner": "org", "repo": "repo", "labels": []any{"bug", "urgent"}, "page": float64(2)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_repository_issues: %v", err)
	}
	if !strings.Contains(gotQuery, "labels=bug%2Curgent") || !strings.Contains(gotQuery, "page=2") || !strings.Contains(gotQuery, "type=issues") {
		t.Fatalf("query = %q", gotQuery)
	}

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "gitea.check_pull_request_merged",
		Input: map[string]any{
			"owner":             "org",
			"repo":              "repo",
			"pullRequestNumber": float64(3),
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("check_pull_request_merged: %v", err)
	}
}

func TestGiteaValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGiteaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "gitea.get_current_user", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"gitea.get_issue", map[string]any{"owner": "org", "repo": "repo", "issueNumber": "01/../02"}},
		{"gitea.get_issue", map[string]any{"owner": "org", "repo": "repo", "issueNumber": float64(0)}},
		{"gitea.merge_pull_request", map[string]any{"owner": "org", "repo": "repo", "pullRequestNumber": float64(1), "do": "invalid"}},
		{"gitea.create_file", map[string]any{"owner": "org", "repo": "repo", "filePath": "../secret"}},
	} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: tc.action, Input: tc.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, creds := range []string{"", "not json", `{"apiKey":" "}`, `{"apiKey":"test-key"}`} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "gitea.get_current_user", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	publicOnly := NewGiteaExecutor()
	_, err = publicOnly.Execute(devtoolsBlockPrivateContext(), contract.ExecuteRequest{
		ActionID:    "gitea.get_current_user",
		Credentials: `{"apiKey":"test-key","baseUrl":"http://127.0.0.1:8080"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "gitea.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
