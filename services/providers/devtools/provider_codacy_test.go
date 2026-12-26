package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const codacyTestCredentials = `{"apiKey":"codacy_secret"}`

func newCodacyTestExecutor(t *testing.T, handler http.HandlerFunc) *CodacyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCodacyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCodacyReadActions(t *testing.T) {
	t.Parallel()

	var paths []string
	var gotAuth string
	executor := newCodacyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		gotAuth = r.Header.Get("api-token")
		switch {
		case strings.HasSuffix(r.URL.Path, "/user"):
			_, _ = io.WriteString(w, `{"data":{"id":"u1"}}`)
		case strings.HasSuffix(r.URL.Path, "/languages/tools"):
			_, _ = io.WriteString(w, `{"data":[{"name":"Go"}]}`)
		case strings.Contains(r.URL.Path, "/patterns/"):
			_, _ = io.WriteString(w, `{"data":{"id":"p1"}}`)
		case strings.Contains(r.URL.Path, "/patterns"):
			_, _ = io.WriteString(w, `{"data":[{"id":"p1"}],"pagination":{"cursor":"c2"}}`)
		case strings.Contains(r.URL.Path, "/repositories/"):
			_, _ = io.WriteString(w, `{"data":{"name":"repo"}}`)
		default:
			_, _ = io.WriteString(w, `{"data":[{"id":"item"}],"pagination":null}`)
		}
	})

	cases := []struct {
		actionID string
		input    map[string]any
		wantKey  string
	}{
		{"codacy.get_current_user", nil, "user"},
		{"codacy.list_user_organizations", map[string]any{"limit": float64(3)}, "organizations"},
		{"codacy.list_repository_analyses", map[string]any{"provider": "gh", "remoteOrganizationName": "org", "search": "api"}, "repositories"},
		{"codacy.get_repository_analysis", map[string]any{"provider": "gh", "remoteOrganizationName": "org", "repositoryName": "repo", "branch": "main"}, "repository"},
		{"codacy.list_tools", nil, "tools"},
		{"codacy.list_languages", nil, "languages"},
		{"codacy.list_tool_patterns", map[string]any{"toolUuid": "tu1", "enabled": true}, "patterns"},
		{"codacy.get_tool_pattern", map[string]any{"toolUuid": "tu1", "patternId": "p1"}, "pattern"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: codacyTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out.(map[string]any)[tc.wantKey] == nil {
			t.Fatalf("%s output = %#v", tc.actionID, out)
		}
	}
	if gotAuth != "codacy_secret" {
		t.Fatalf("api-token = %q", gotAuth)
	}
	if paths[0] != "/api/v3/user" || !strings.Contains(paths[1], "limit=3") ||
		paths[2] != "/api/v3/analysis/organizations/gh/org/repositories?search=api" ||
		!strings.Contains(paths[6], "enabled=true") {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestCodacyErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCodacyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/user":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad codacy_secret"}`)
		case "/api/v3/tools":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"not found"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "codacy.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codacy.list_repository_analyses", Input: map[string]any{"provider": "gh"}, Credentials: codacyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codacy.list_tools", Input: map[string]any{"limit": float64(0)}, Credentials: codacyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codacy.get_current_user", Credentials: codacyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "codacy_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codacy.get_tool_pattern", Input: map[string]any{"toolUuid": "t", "patternId": "p"}, Credentials: codacyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "codacy.list_tools", Credentials: codacyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
