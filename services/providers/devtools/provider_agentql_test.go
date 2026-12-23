package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const agentqlTestCredentials = `{"apiKey":"test-key"}`

func newAgentqlTestExecutor(t *testing.T, handler http.HandlerFunc) *agentqlExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAgentqlExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAgentqlQueryData(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newAgentqlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/query-data" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "test-key" || r.Header.Get("x-tf-request-origin") != "rest-api-data" {
			t.Errorf("headers = %v", r.Header)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"data":{"title":"Example"},"metadata":{"request_id":"r1"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "agentql.query_data",
		Input: map[string]any{
			"url":   " https://example.com ",
			"query": "{ title }",
			"params": map[string]any{
				"mode":                  "fast",
				"wait_for":              float64(2),
				"is_screenshot_enabled": false,
				"proxy":                 map[string]any{"type": "tetra", "country_code": "tw"},
			},
		},
		Credentials: agentqlTestCredentials,
	})
	if err != nil {
		t.Fatalf("query_data: %v", err)
	}
	if body["url"] != "https://example.com" || body["query"] != "{ title }" {
		t.Fatalf("body = %#v", body)
	}
	params := body["params"].(map[string]any)
	if params["mode"] != "fast" || params["wait_for"] != float64(2) || params["is_screenshot_enabled"] != false {
		t.Fatalf("params = %#v", params)
	}
	proxy := params["proxy"].(map[string]any)
	if proxy["country_code"] != "TW" {
		t.Fatalf("proxy = %#v", proxy)
	}
	if out.(map[string]any)["data"].(map[string]any)["title"] != "Example" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAgentqlGetUsage(t *testing.T) {
	t.Parallel()

	executor := newAgentqlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/usage" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":{"api_key_usage":{"current_cycle":null,"lifetime":3}},"metadata":{"request_id":"r"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "agentql.get_usage",
		Credentials: agentqlTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_usage: %v", err)
	}
	usage := out.(map[string]any)["data"].(map[string]any)["api_key_usage"].(map[string]any)
	if usage["lifetime"] != float64(3) {
		t.Fatalf("usage = %#v", usage)
	}
}

func TestAgentqlCreateBrowserSession(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newAgentqlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/tetra/sessions" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"session_id":"s1","cdp_url":"wss://cdp","base_url":"https://view"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "agentql.create_browser_session",
		Input: map[string]any{
			"shutdown_mode":              "on_disconnect",
			"inactivity_timeout_seconds": float64(60),
			"branding":                   false,
			"proxy":                      map[string]any{"type": "custom", "url": "http://proxy:8080"},
		},
		Credentials: agentqlTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_browser_session: %v", err)
	}
	if body["shutdown_mode"] != "on_disconnect" || body["inactivity_timeout_seconds"] != float64(60) || body["branding"] != false {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["session_id"] != "s1" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAgentqlListSessionUsage(t *testing.T) {
	t.Parallel()

	executor := newAgentqlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tetra/usage" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("status") != "running" || query.Get("limit") != "5" || query.Get("page") != "2" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `{"items":[],"total":0,"limit":5,"page":2,"total_pages":0,"has_more":false}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "agentql.list_session_usage",
		Input:       map[string]any{"status": "running", "limit": float64(5), "page": float64(2)},
		Credentials: agentqlTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_session_usage: %v", err)
	}
}

func TestAgentqlInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAgentqlTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the upstream must not be called")
	})

	cases := []map[string]any{
		{"query": "q"},
		{"html": "<p/>"},
		{"url": "https://example.com"},
	}
	for _, input := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "agentql.query_data",
			Input:       input,
			Credentials: agentqlTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "agentql.create_browser_session",
		Input:       map[string]any{"proxy": map[string]any{"type": "custom"}},
		Credentials: agentqlTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestAgentqlErrors(t *testing.T) {
	t.Parallel()

	var status int
	executor := newAgentqlTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"nope"}`)
	})

	status = http.StatusTooManyRequests
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentql.get_usage", Credentials: agentqlTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusInternalServerError
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentql.get_usage", Credentials: agentqlTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusOK
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "agentql.create_browser_session",
		Credentials: agentqlTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentql.get_usage"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentql.unknown", Credentials: agentqlTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
