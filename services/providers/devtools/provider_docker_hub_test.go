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

const dockerHubTestCredentials = `{"apiKey":"alice:dck-secret"}`

func newDockerHubTestExecutor(t *testing.T, handler http.HandlerFunc) *dockerHubExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &dockerHubExecutor{client: server.Client(), baseURL: server.URL}
}

func TestDockerHubActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action   string
		method   string
		path     string
		input    map[string]any
		wantBody string
		response string
		wantKey  string
	}{
		{"docker_hub.list_repositories", http.MethodGet, "/v2/namespaces/alice/repositories", map[string]any{"namespace": "alice", "pageSize": 10}, "", `{"count":1,"results":[{"name":"app"}]}`, "results"},
		{"docker_hub.get_repository", http.MethodGet, "/v2/namespaces/alice/repositories/app", map[string]any{"namespace": "alice", "repository": "app"}, "", `{"name":"app"}`, "repository"},
		{"docker_hub.create_repository", http.MethodPost, "/v2/namespaces/alice/repositories", map[string]any{"namespace": "alice", "name": "new"}, `"name":"new"`, `{"name":"new"}`, "repository"},
		{"docker_hub.get_tag", http.MethodGet, "/v2/namespaces/alice/repositories/app/tags/latest", map[string]any{"namespace": "alice", "repository": "app", "tag": "latest"}, "", `{"name":"latest","images":[{"digest":"sha256:abc"}]}`, "tag"},
		{"docker_hub.list_org_members", http.MethodGet, "/v2/orgs/acme/members", map[string]any{"orgName": "acme"}, "", `{"count":0,"results":[]}`, "results"},
		{"docker_hub.add_org_member", http.MethodPost, "/v2/invites/bulk", map[string]any{"orgName": "acme", "invitee": "bob"}, `"invitees":["bob"]`, `{"results":[]}`, "invitees"},
		{"docker_hub.remove_org_member", http.MethodDelete, "/v2/orgs/acme/members/bob", map[string]any{"orgName": "acme", "username": "bob"}, "", ``, "removed"},
		{"docker_hub.list_org_access_tokens", http.MethodGet, "/v2/orgs/acme/access-tokens", map[string]any{"orgName": "acme"}, "", `{"count":0,"results":[]}`, "results"},
		{"docker_hub.list_teams", http.MethodGet, "/v2/orgs/acme/groups", map[string]any{"orgName": "acme"}, "", `{"count":0,"results":[]}`, "results"},
		{"docker_hub.get_team", http.MethodGet, "/v2/orgs/acme/groups/devs", map[string]any{"orgName": "acme", "teamName": "devs"}, "", `{"name":"devs"}`, "team"},
		{"docker_hub.delete_team", http.MethodDelete, "/v2/orgs/acme/groups/devs", map[string]any{"orgName": "acme", "teamName": "devs"}, "", ``, "deleted"},
		{"docker_hub.list_team_members", http.MethodGet, "/v2/orgs/acme/groups/devs/members", map[string]any{"orgName": "acme", "teamName": "devs"}, "", `{"count":0,"results":[]}`, "results"},
		{"docker_hub.remove_team_member", http.MethodDelete, "/v2/orgs/acme/groups/devs/members/bob", map[string]any{"orgName": "acme", "teamName": "devs", "username": "bob"}, "", ``, "removed"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDockerHubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == "/v2/auth/token" {
					body, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(body), `"identifier":"alice"`) || !strings.Contains(string(body), `"secret":"dck-secret"`) {
						t.Errorf("token body = %s", body)
					}
					_, _ = io.WriteString(w, `{"access_token":"hub-derived-token"}`)
					return
				}
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer hub-derived-token" {
					t.Errorf("Authorization = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: dockerHubTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDockerHubGetImageAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDockerHubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/auth/token" {
			_, _ = io.WriteString(w, `{"access_token":"hub-derived-token"}`)
			return
		}
		if r.URL.Path == "/v2/namespaces/alice/repositories/app/tags" {
			_, _ = io.WriteString(w, `{"results":[{"name":"latest","images":[{"digest":"sha256:abc"}]}],"next":null}`)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"bad dck-secret hub-derived-token"}`)
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docker_hub.get_image", Credentials: dockerHubTestCredentials,
		Input: map[string]any{"namespace": "alice", "repository": "app", "digest": "sha256:abc"},
	})
	if err != nil {
		t.Fatalf("get_image: %v", err)
	}
	if out.(map[string]any)["image"] == nil {
		t.Errorf("output = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docker_hub.list_repositories", Credentials: dockerHubTestCredentials,
		Input: map[string]any{"namespace": "alice"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "dck-secret") || strings.Contains(err.Error(), "hub-derived-token") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docker_hub.list_repositories", Credentials: `{"apiKey":"invalid"}`,
		Input: map[string]any{"namespace": "alice"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
