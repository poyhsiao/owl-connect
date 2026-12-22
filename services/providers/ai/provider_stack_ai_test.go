package ai

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

func stackAiTestExecutor(server *httptest.Server) *stackAiExecutor {
	return &stackAiExecutor{client: server.Client(), baseURL: server.URL}
}

func stackAiTestCredentials() string {
	return `{"apiKey":"secret-key","organizationId":"org_1","flowId":"flow_1"}`
}

func assertRuntimeStatus(t *testing.T, err error, code string, status int) {
	t.Helper()

	runtimeError, ok := err.(*contract.RuntimeError)
	if !ok || runtimeError.Code != code || runtimeError.Status != status {
		t.Fatalf("error = %#v, want code %q status %d", err, code, status)
	}
}

func TestStackAiActions(t *testing.T) {
	t.Parallel()
	var method, path, query, body string
	var headers http.Header
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		headers = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		_, _ = io.WriteString(w, response)
	})
	executor := stackAiTestExecutor(server)
	credentials := stackAiTestCredentials()

	response = `{"result":{"run_id":"run-1","status":"completed","output":{"answer":"hi"},"text":"hi","extra":1}}`
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "stack_ai.run_flow",
		Input:       map[string]any{"userId": "user-1", "variables": map[string]any{"topic": "go"}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("run flow: %v", err)
	}
	if method != http.MethodPost || path != "/inference/v0/run/org_1/flow_1" || query != "" {
		t.Fatalf("request = %s %s?%s", method, path, query)
	}
	if got := headers.Get("authorization"); got != "Bearer secret-key" {
		t.Fatalf("authorization = %q", got)
	}
	if got := headers.Get("content-type"); got != "application/json" {
		t.Fatalf("content-type = %q", got)
	}
	if got := headers.Get("accept"); got != "application/json" {
		t.Fatalf("accept = %q", got)
	}
	if got := headers.Get("user-agent"); got != providers.ProviderUserAgent {
		t.Fatalf("user-agent = %q", got)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatalf("body: %v", err)
	}
	if sent["user_id"] != "user-1" {
		t.Fatalf("body = %#v", sent)
	}
	if variables, _ := sent["variables"].(map[string]any); variables["topic"] != "go" {
		t.Fatalf("body = %#v", sent)
	}
	result, _ := out.(map[string]any)
	if result["runId"] != "run-1" || result["status"] != "completed" || result["text"] != "hi" {
		t.Fatalf("out = %#v", out)
	}
	if output, _ := result["output"].(map[string]any); output["answer"] != "hi" {
		t.Fatalf("out = %#v", out)
	}
	if raw, _ := result["raw"].(map[string]any); raw["result"] == nil {
		t.Fatalf("raw = %#v", result["raw"])
	}

	response = `{"run":{"run_id":"run-9","status":"finished","created_at":"2026-01-01T00:00:00Z","finished_at":"2026-01-02T00:00:00Z","user_id":"user-9","conversation_id":"conv-9","output":"done","text":"done","usage":{"tokens":3}}}`
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "stack_ai.get_run_metadata",
		Input:       map[string]any{"runId": "run-9"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get run metadata: %v", err)
	}
	if method != http.MethodGet || path != "/inference/v0/run/org_1/flow_1/metadata" || query != "run_id=run-9" {
		t.Fatalf("request = %s %s?%s", method, path, query)
	}
	if body != "" {
		t.Fatalf("body = %q", body)
	}
	if got := headers.Get("content-type"); got != "" {
		t.Fatalf("content-type = %q", got)
	}
	run, _ := out.(map[string]any)["run"].(map[string]any)
	if run["runId"] != "run-9" || run["status"] != "finished" ||
		run["createdAt"] != "2026-01-01T00:00:00Z" || run["finishedAt"] != "2026-01-02T00:00:00Z" ||
		run["userId"] != "user-9" || run["conversationId"] != "conv-9" || run["text"] != "done" {
		t.Fatalf("run = %#v", run)
	}
	if usage, _ := run["usage"].(map[string]any); usage["tokens"] != float64(3) {
		t.Fatalf("usage = %#v", run["usage"])
	}
}

func TestStackAiNormalizationFallbacks(t *testing.T) {
	t.Parallel()
	response := `{"status":"queued","response":"hello"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, response)
	})
	executor := stackAiTestExecutor(server)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "stack_ai.run_flow",
		Input:       map[string]any{"userId": "user-1"},
		Credentials: stackAiTestCredentials(),
	})
	if err != nil {
		t.Fatalf("run flow: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["runId"] != nil || result["status"] != "queued" || result["text"] != "hello" {
		t.Fatalf("out = %#v", out)
	}
	if result["output"] != "hello" {
		t.Fatalf("output = %#v", result["output"])
	}

	response = `{"status":"running"}`
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "stack_ai.get_run_metadata",
		Input:       map[string]any{"runId": "fallback-id"},
		Credentials: stackAiTestCredentials(),
	})
	if err != nil {
		t.Fatalf("get run metadata: %v", err)
	}
	run, _ := out.(map[string]any)["run"].(map[string]any)
	if run["runId"] != "fallback-id" || run["usage"] != nil {
		t.Fatalf("run = %#v", run)
	}
}

func TestStackAiInputAndCredentialValidation(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})
	executor := stackAiTestExecutor(server)
	credentials := stackAiTestCredentials()

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "stack_ai.run_flow",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "stack_ai.get_run_metadata",
		Input:       map[string]any{"runId": " "},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stack_ai.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, credential := range []string{
		"",
		"not json",
		`{"organizationId":"org","flowId":"flow"}`,
		`{"apiKey":"key","flowId":"flow"}`,
		`{"apiKey":"key","organizationId":"org"}`,
	} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "stack_ai.run_flow",
			Input:       map[string]any{"userId": "user-1"},
			Credentials: credential,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestStackAiErrorMapping(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := stackAiTestExecutor(server)

	tests := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusBadRequest, body: `{"error":{"message":"bad input"}}`, code: "provider_error", want: 400},
		{status: http.StatusUnauthorized, body: `{"message":"bad key"}`, code: "provider_error", want: 502},
		{status: http.StatusForbidden, body: `{"detail":"blocked"}`, code: "provider_error", want: 502},
		{status: http.StatusTooManyRequests, body: `{"error_message":"slow down"}`, code: "rate_limited", want: 429},
		{status: http.StatusInternalServerError, body: `{}`, code: "provider_error", want: 502},
	}
	for _, tt := range tests {
		status, response = tt.status, tt.body
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "stack_ai.run_flow",
			Input:       map[string]any{"userId": "user-1"},
			Credentials: stackAiTestCredentials(),
		})
		assertRuntimeStatus(t, err, tt.code, tt.want)
	}

	status, response = http.StatusOK, "not json"
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "stack_ai.run_flow",
		Input:       map[string]any{"userId": "user-1"},
		Credentials: stackAiTestCredentials(),
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestStackAiIdentity(t *testing.T) {
	t.Parallel()
	var method, path, query string
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{}`)
	})
	executor := stackAiTestExecutor(server)

	identity, err := executor.QueryIdentity(context.Background(), stackAiTestCredentials())
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if identity != "stack_ai:org_1/flow_1" {
		t.Fatalf("identity = %q", identity)
	}
	if method != http.MethodGet || path != "/inference/v0/run/org_1/flow_1/metadata" || query != "" {
		t.Fatalf("request = %s %s?%s", method, path, query)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), stackAiTestCredentials())
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusTooManyRequests
	_, err = executor.QueryIdentity(context.Background(), stackAiTestCredentials())
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}

func TestStackAiProxy(t *testing.T) {
	t.Parallel()
	var method, path string
	var query url.Values
	var headers http.Header
	var body string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.Query()
		headers = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("server url: %v", err)
	}
	proxy := NewStackAiProxy()
	proxy.baseURL = "http://localhost:" + parsed.Port()
	proxy.forward.Resolve = func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()

	response, err := proxy.Proxy(ctx, contract.ProxyRequest{
		Service:     "stack_ai",
		Method:      http.MethodPost,
		Path:        "/extra",
		Query:       map[string][]string{"x": {"1", "2"}},
		Headers:     map[string][]string{"X-Custom": {"kept"}, "Authorization": {"caller-value"}},
		Body:        []byte(`{"a":1}`),
		ContentType: "application/json",
		Credentials: stackAiTestCredentials(),
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if response.Status != http.StatusCreated || string(response.Body) != `{"ok":true}` {
		t.Fatalf("response = %#v", response)
	}
	if method != http.MethodPost || path != "/inference/v0/run/org_1/flow_1/extra" {
		t.Fatalf("request = %s %s", method, path)
	}
	if values := query["x"]; len(values) != 2 || values[0] != "1" || values[1] != "2" {
		t.Fatalf("query = %#v", query)
	}
	if got := headers.Get("authorization"); got != "Bearer secret-key" {
		t.Fatalf("authorization = %q", got)
	}
	if got := headers.Get("x-custom"); got != "kept" {
		t.Fatalf("x-custom = %q", got)
	}
	if got := headers.Get("user-agent"); got != providers.ProviderUserAgent {
		t.Fatalf("user-agent = %q", got)
	}
	if body != `{"a":1}` {
		t.Fatalf("body = %q", body)
	}

	_, err = proxy.Proxy(ctx, contract.ProxyRequest{Method: http.MethodGet, Path: "/extra"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
