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

func newEdgeOneMakersTestExecutor(t *testing.T, handler http.HandlerFunc) *edgeOneMakersExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEdgeOneMakersExecutor()
	executor.AllowPrivateNetwork = true
	executor.globalURL = server.URL
	executor.chinaURL = server.URL

	return executor
}

func edgeOneMakersTestCredential(serverURL string) string {
	return `{"apiKey":"s3cr3t-key","region":"global","baseUrl":"` + serverURL + `"}`
}

func TestEdgeOneMakersActions(t *testing.T) {
	t.Parallel()

	var actions []string
	var authorization string
	executor := newEdgeOneMakersTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		action, _ := body["Action"].(string)
		actions = append(actions, action)
		response := map[string]any{}
		switch action {
		case "DescribePagesProjects":
			response["Projects"] = []any{map[string]any{"ProjectId": "proj_1", "Name": "Site", "Status": "Active", "Area": "global", "PresetDomain": "site.edgeone.app", "CreatedOn": "2026-01-01"}}
			response["TotalCount"] = 1
		case "DescribePagesDeployments":
			response["Deployments"] = []any{map[string]any{"DeploymentId": "dep_1", "ProjectId": "proj_1", "Env": "Preview", "Status": "Success", "PreviewUrl": "dep1.edgeone.app"}}
			response["TotalCount"] = 1
		case "DescribePagesDeploymentLog":
			response["LogUrl"] = "https://logs.example.com/dep_1"
		case "DescribePagesProjectEnvs":
			response["EnvVars"] = []any{map[string]any{"Id": "env_1", "Key": "A", "Value": "1", "Comment": "c"}}
		case "DescribePagesEncipherToken":
			response["Token"] = "tok"
			response["Timestamp"] = 123
		default:
			response["Result"] = "ok"
		}
		encoded, _ := json.Marshal(map[string]any{"Code": 0, "Data": map[string]any{"Response": response}})
		_, _ = w.Write(encoded)
	})

	credential := edgeOneMakersTestCredential("http://localhost")

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"edgeone_makers.list_projects", map[string]any{"page": 0, "pageSize": 10, "name": "Site"}},
		{"edgeone_makers.get_project", map[string]any{"projectId": "proj_1"}},
		{"edgeone_makers.update_project", map[string]any{"projectId": "proj_1", "name": "New"}},
		{"edgeone_makers.delete_project", map[string]any{"projectId": "proj_1"}},
		{"edgeone_makers.list_deployments", map[string]any{"projectId": "proj_1", "status": []any{"Success"}}},
		{"edgeone_makers.get_deployment", map[string]any{"projectId": "proj_1", "deploymentId": "dep_1"}},
		{"edgeone_makers.get_deployment_log", map[string]any{"projectId": "proj_1", "deploymentId": "dep_1"}},
		{"edgeone_makers.list_environment_variables", map[string]any{"projectId": "proj_1"}},
		{"edgeone_makers.set_environment_variables", map[string]any{"projectId": "proj_1", "envVars": []any{map[string]any{"key": "A", "value": "2"}}}},
		{"edgeone_makers.delete_environment_variables", map[string]any{"projectId": "proj_1", "keys": []any{"A"}}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credential, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if authorization != "Bearer s3cr3t-key" {
		t.Fatalf("authorization = %q", authorization)
	}
	if len(actions) != 13 || actions[0] != "DescribePagesProjects" {
		t.Fatalf("actions = %v", actions)
	}
}

func TestEdgeOneMakersWebhookAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEdgeOneMakersTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"Code":110,"Message":"s3cr3t-key throttled"}`)
	})
	credential := edgeOneMakersTestCredential("http://localhost")

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "edgeone_makers.get_project", Credentials: credential, Input: map[string]any{"projectId": "proj_1"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, invalid := range []string{"", "not-json", `{"apiKey":"k","region":"mars"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "edgeone_makers.get_project", Credentials: invalid, Input: map[string]any{"projectId": "proj_1"},
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"edgeone_makers.get_project", nil},
		{"edgeone_makers.set_environment_variables", map[string]any{"projectId": "p", "envVars": []any{}}},
		{"edgeone_makers.set_environment_variables", map[string]any{"projectId": "p", "envVars": []any{map[string]any{"key": "A"}, map[string]any{"key": "A"}}}},
		{"edgeone_makers.delete_environment_variables", map[string]any{"projectId": "p", "keys": []any{"A", "A"}}},
		{"edgeone_makers.trigger_deployment_webhook", map[string]any{"webhookUrl": "file:///etc/passwd"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credential, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "edgeone_makers.unknown", Credentials: credential,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestEdgeOneMakersProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"token":"s3cr3t-key"}`)
	})
	proxy := NewEdgeOneMakersProxy()
	proxy.globalURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodPost, Path: "/",
		Credentials: `{"apiKey":"s3cr3t-key","region":"global","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
