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

func TestLaravelCloudExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, auth string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/meta/organization":
			_, _ = io.WriteString(w, `{"data":{"id":"org1","type":"organizations","attributes":{"name":"Acme"}}}`)
		case r.URL.Path == "/meta/regions":
			_, _ = io.WriteString(w, `{"data":[{"region":"us","label":"US"}]}`)
		case r.URL.Path == "/applications" || strings.HasSuffix(r.URL.Path, "/environments"):
			_, _ = io.WriteString(w, `{"data":[{"id":"app1","type":"applications","attributes":{"name":"App"}}],"links":{"next":null},"meta":{"total":1}}`)
		case strings.HasPrefix(r.URL.Path, "/applications/"):
			_, _ = io.WriteString(w, `{"data":{"id":"app1","type":"applications","attributes":{"name":"App"}},"included":[]}`)
		case strings.HasSuffix(r.URL.Path, "/deployments"):
			_, _ = io.WriteString(w, `{"data":[{"id":"dep1","type":"deployments","attributes":{"status":"success"}}]}`)
		case strings.HasPrefix(r.URL.Path, "/environments/"):
			_, _ = io.WriteString(w, `{"data":{"id":"env1","type":"environments","attributes":{"name":"prod"}}}`)
		case strings.HasPrefix(r.URL.Path, "/deployments/"):
			_, _ = io.WriteString(w, `{"data":{"id":"dep1","type":"deployments","attributes":{"status":"success"}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})
	executor := NewLaravelCloudExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"lc-secret"}`

	for _, tc := range []struct {
		action, path, query, key string
		input                    map[string]any
	}{
		{"laravel_cloud.get_organization", "/meta/organization", "", "organization", nil},
		{"laravel_cloud.list_regions", "/meta/regions", "", "regions", nil},
		{"laravel_cloud.list_applications", "/applications", "filter%5Bname%5D=App&include=env%2Cdeploy", "applications", map[string]any{"name": "App", "include": []any{"env", "deploy"}}},
		{"laravel_cloud.get_application", "/applications/app1", "", "application", map[string]any{"applicationId": "app1"}},
		{"laravel_cloud.list_environments", "/applications/app1/environments", "filter%5Bstatus%5D=active", "environments", map[string]any{"applicationId": "app1", "status": "active"}},
		{"laravel_cloud.get_environment", "/environments/env1", "", "environment", map[string]any{"environmentId": "env1"}},
		{"laravel_cloud.list_deployments", "/environments/env1/deployments", "filter%5Bbranch_name%5D=main", "deployments", map[string]any{"environmentId": "env1", "branchName": "main"}},
		{"laravel_cloud.get_deployment", "/deployments/dep1", "", "deployment", map[string]any{"deploymentId": "dep1"}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != http.MethodGet || last.path != tc.path || last.query != tc.query || last.auth != "Bearer lc-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	for _, action := range []string{
		"laravel_cloud.get_application", "laravel_cloud.list_environments",
		"laravel_cloud.get_environment", "laravel_cloud.list_deployments", "laravel_cloud.get_deployment",
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "laravel_cloud.list_regions"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "laravel_cloud.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid lc-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "laravel_cloud.get_organization", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "lc-secret") {
		t.Fatalf("error leaked secret: %v", err)
	}
}
