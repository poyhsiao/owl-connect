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

const metatextaiTestCredentials = `{"apiKey":"mta-secret","applicationId":"app1"}`

func TestMetatextaiExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMetatextaiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	status, body = http.StatusOK, `[{"id":"p1"}]`
	out, err := execute("metatextai.list_policies", metatextaiTestCredentials, nil)
	if err != nil {
		t.Fatalf("list_policies: %v", err)
	}
	if lastRequest.Method != http.MethodGet || lastRequest.URL.Path != "/v1/applications/app1/policies" || lastRequest.Header.Get("Authorization") != "Bearer mta-secret" {
		t.Fatalf("list_policies = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	policies, _ := out.(map[string]any)["policies"].([]any)
	if len(policies) != 1 {
		t.Fatalf("list_policies = %#v", out)
	}

	status, body = http.StatusOK, `{"id":"p2","name":"safe"}`
	out, err = execute("metatextai.create_policy", metatextaiTestCredentials, map[string]any{"name": "safe", "type": "input"})
	if err != nil {
		t.Fatalf("create_policy: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/v1/applications/app1/policies" || !strings.Contains(lastBody, `"name":"safe"`) {
		t.Fatalf("create_policy = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastBody)
	}
	if out.(map[string]any)["policy"].(map[string]any)["name"] != "safe" {
		t.Fatalf("create_policy = %#v", out)
	}

	status, body = http.StatusOK, `{"verdict":"allow"}`
	out, err = execute("metatextai.evaluate", metatextaiTestCredentials, map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hi"}}})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if lastRequest.URL.Path != "/v1/evaluate" || !strings.Contains(lastBody, `"application":"app1"`) {
		t.Fatalf("evaluate = %s %s", lastRequest.URL.Path, lastBody)
	}
	if out.(map[string]any)["result"].(map[string]any)["verdict"] != "allow" {
		t.Fatalf("evaluate = %#v", out)
	}

	status, body = http.StatusOK, `{"passed":true}`
	if _, err := execute("metatextai.run_test_scan", metatextaiTestCredentials, map[string]any{"probes": []any{"p1"}}); err != nil {
		t.Fatalf("run_test_scan: %v", err)
	}
	if lastRequest.URL.Path != "/v1/tests/run-scan" || !strings.Contains(lastBody, `"probes":["p1"]`) {
		t.Fatalf("run_test_scan = %s %s", lastRequest.URL.Path, lastBody)
	}

	status, body = http.StatusUnauthorized, `{"message":"bad key mta-secret"}`
	_, err = execute("metatextai.list_policies", metatextaiTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mta-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow"}`
	_, err = execute("metatextai.list_policies", metatextaiTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("metatextai.list_policies", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("metatextai.list_policies", `{"apiKey":"k"}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
