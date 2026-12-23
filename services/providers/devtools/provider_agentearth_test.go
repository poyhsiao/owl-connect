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

const agentearthTestCredentials = `{"apiKey":"test-key"}`

func newAgentearthTestExecutor(t *testing.T, handler http.HandlerFunc) *agentearthExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAgentearthExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAgentearthGetAccount(t *testing.T) {
	t.Parallel()

	executor := newAgentearthTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/account" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Api-Key") != "test-key" || r.Header.Get("accept") != "application/json" {
			t.Errorf("headers = %v", r.Header)
		}
		_, _ = io.WriteString(w, `{"error_no":0,"error_msg":"ok","user_id":"u1","user_name":"Kim","key_name":"key","credit":"10.00000000"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "agentearth.get_account",
		Credentials: agentearthTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	payload := out.(map[string]any)
	if payload["user_id"] != "u1" || payload["credit"] != "10.00000000" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestAgentearthListTools(t *testing.T) {
	t.Parallel()

	executor := newAgentearthTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/list" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("page") != "2" || query.Get("page_size") != "10" || query.Get("keyword") != "scrape" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `{"error_no":0,"error_msg":"ok","total":1,"tools":[{"tool_name":"t","tool_url":"https://agentearth.ai/agent-api/v1/tool/execute?id=1"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "agentearth.list_tools",
		Input:       map[string]any{"page": float64(2), "page_size": float64(10), "keyword": "scrape"},
		Credentials: agentearthTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	if tools := out.(map[string]any)["tools"].([]any); len(tools) != 1 {
		t.Fatalf("tools = %#v", tools)
	}
}

func TestAgentearthRecommendTools(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newAgentearthTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/recommend" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Api-Key") != "test-key" || r.Header.Get("content-type") != "application/json" {
			t.Errorf("headers = %v", r.Header)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"error_no":0,"error_msg":"ok","total":0,"tools":[]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "agentearth.recommend_tools",
		Input:       map[string]any{"query": "find prices", "limit": float64(3)},
		Credentials: agentearthTestCredentials,
	})
	if err != nil {
		t.Fatalf("recommend_tools: %v", err)
	}
	if body["query"] != "find prices" || body["limit"] != float64(3) {
		t.Fatalf("body = %#v", body)
	}
}

func TestAgentearthExecuteTool(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newAgentearthTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/execute" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("tool") != "weather" || r.URL.Query().Get("version") != "2" {
			t.Errorf("query = %v", r.URL.Query())
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"error_no":0,"error_msg":"ok","result":{"temperature":20}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "agentearth.execute_tool",
		Input: map[string]any{
			"tool_url": "https://agentearth.ai/agent-api/v1/tool/execute?tool=weather&version=2",
			"params":   map[string]any{"city": "Taipei"},
		},
		Credentials: agentearthTestCredentials,
	})
	if err != nil {
		t.Fatalf("execute_tool: %v", err)
	}
	params := body["params"].(map[string]any)
	if params["city"] != "Taipei" {
		t.Fatalf("body = %#v", body)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["temperature"] != float64(20) {
		t.Fatalf("result = %#v", result)
	}
}

func TestAgentearthInvalidToolURL(t *testing.T) {
	t.Parallel()

	executor := newAgentearthTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the upstream must not be called")
	})

	for _, toolURL := range []string{
		"https://evil.example/agent-api/v1/tool/execute",
		"http://agentearth.ai/agent-api/v1/tool/execute",
		"https://agentearth.ai/other",
		"https://user:pass@agentearth.ai/agent-api/v1/tool/execute",
		"https://agentearth.ai/agent-api/v1/tool/execute#fragment",
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "agentearth.execute_tool",
			Input:       map[string]any{"tool_url": toolURL},
			Credentials: agentearthTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "agentearth.execute_tool",
		Credentials: agentearthTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestAgentearthErrors(t *testing.T) {
	t.Parallel()

	var status int
	var payload string
	executor := newAgentearthTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, payload)
	})

	status, payload = http.StatusTooManyRequests, `{"error_no":1,"error_msg":"slow down"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentearth.get_account", Credentials: agentearthTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, payload = http.StatusInternalServerError, `{"error_no":1,"error_msg":"boom"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentearth.get_account", Credentials: agentearthTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, payload = http.StatusOK, `{"error_no":7,"error_msg":"bad key"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentearth.get_account", Credentials: agentearthTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, payload = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentearth.get_account", Credentials: agentearthTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentearth.get_account"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "agentearth.unknown", Credentials: agentearthTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
