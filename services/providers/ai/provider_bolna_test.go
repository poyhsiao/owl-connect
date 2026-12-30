package ai

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bolnaTestCredentials = `{"apiKey":"test-key"}`

func newBolnaTestExecutor(t *testing.T, handler http.HandlerFunc) *bolnaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBolnaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBolnaActions(t *testing.T) {
	t.Parallel()

	var gotAuthorization string
	var gotQuery url.Values
	var gotPath string
	executor := newBolnaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization, gotQuery, gotPath = r.Header.Get("Authorization"), r.URL.Query(), r.URL.Path
		switch r.URL.Path {
		case "/user/me":
			_, _ = io.WriteString(w, `{"id":"u1","name":"Alice","email":"a@example.com","wallet":10.5,"concurrency":{"max":5,"current":2}}`)
		case "/v2/agent/all":
			_, _ = io.WriteString(w, `[{"id":"a1","agent_name":"Agent","created_at":"2024-01-01","tasks":[{"task_type":"conversation"}],"ingest_source_config":null}]`)
		case "/v2/agent/a1":
			_, _ = io.WriteString(w, `{"id":"a1","agent_name":"Agent","agent_status":"active","created_at":"2024-01-01"}`)
		case "/v2/agent/a1/executions":
			_, _ = io.WriteString(w, `{"page_number":1,"page_size":10,"total":1,"has_more":false,"data":[{"id":"e1","agent_id":"a1","status":"completed","created_at":"2024-01-01","total_cost":3.5,"extracted_data":null}]}`)
		case "/executions/e1":
			_, _ = io.WriteString(w, `{"id":"e1","agent_id":"a1","status":"completed","created_at":"2024-01-01","cost_breakdown":{"llm":1}}`)
		case "/executions/e1/log":
			_, _ = io.WriteString(w, `{"status":"ok","data":[{"created_at":"2024-01-01","type":"request","component":"llm","data":"{}","provider":"openai"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bolna.get_user_info", Credentials: bolnaTestCredentials})
	if err != nil {
		t.Fatalf("get_user_info: %v", err)
	}
	if gotAuthorization != "Bearer test-key" || gotPath != "/user/me" {
		t.Fatalf("auth = %q, path = %q", gotAuthorization, gotPath)
	}
	user := out.(map[string]any)["user"].(map[string]any)
	if user["email"] != "a@example.com" || user["wallet"] != 10.5 || user["concurrency"].(map[string]any)["max"] != 5 {
		t.Fatalf("user = %#v", user)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bolna.list_agents", Credentials: bolnaTestCredentials})
	if err != nil {
		t.Fatalf("list_agents: %v", err)
	}
	agent := out.(map[string]any)["agents"].([]any)[0].(map[string]any)
	if agent["agent_name"] != "Agent" || len(agent["tasks"].([]any)) != 1 {
		t.Fatalf("agent = %#v", agent)
	}
	if value, ok := agent["ingest_source_config"]; !ok || value != nil {
		t.Fatalf("ingest_source_config = %#v", agent["ingest_source_config"])
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bolna.get_agent", Credentials: bolnaTestCredentials, Input: map[string]any{"agent_id": "a1"}}); err != nil {
		t.Fatalf("get_agent: %v", err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bolna.list_agent_executions", Credentials: bolnaTestCredentials, Input: map[string]any{
		"agent_id": "a1", "page_number": float64(1), "page_size": float64(10), "answered_by_voice_mail": true,
	}})
	if err != nil {
		t.Fatalf("list_agent_executions: %v", err)
	}
	if gotQuery.Get("page_size") != "10" || gotQuery.Get("answered_by_voice_mail") != "true" {
		t.Fatalf("query = %v", gotQuery)
	}
	page := out.(map[string]any)
	if page["total"] != 1 || page["has_more"] != false || len(page["executions"].([]any)) != 1 {
		t.Fatalf("page = %#v", page)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bolna.get_execution", Credentials: bolnaTestCredentials, Input: map[string]any{"execution_id": "e1"}})
	if err != nil {
		t.Fatalf("get_execution: %v", err)
	}
	if out.(map[string]any)["execution"].(map[string]any)["cost_breakdown"].(map[string]any)["llm"] != float64(1) {
		t.Fatalf("execution = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bolna.get_execution_raw_logs", Credentials: bolnaTestCredentials, Input: map[string]any{"execution_id": "e1"}})
	if err != nil {
		t.Fatalf("get_execution_raw_logs: %v", err)
	}
	logs := out.(map[string]any)["logs"].([]any)
	if out.(map[string]any)["status"] != "ok" || logs[0].(map[string]any)["provider"] != "openai" {
		t.Fatalf("logs = %#v", out)
	}
}

func TestBolnaCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBolnaExecutor()
	for _, credentials := range []string{"", "nope", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bolna.get_user_info", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBolnaInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBolnaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing agent id", "bolna.get_agent", nil},
		{"missing execution id", "bolna.get_execution", map[string]any{}},
		{"page size not integer", "bolna.list_agent_executions", map[string]any{"agent_id": "a1", "page_size": 1.5}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: test.action, Credentials: bolnaTestCredentials, Input: test.input})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBolnaUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name       string
		status     int
		action     string
		input      map[string]any
		code       string
		wantStatus int
	}{
		{"server", http.StatusInternalServerError, "bolna.get_user_info", nil, "provider_error", http.StatusBadGateway},
		{"rate limit", http.StatusTooManyRequests, "bolna.get_user_info", nil, "rate_limited", http.StatusTooManyRequests},
		{"not found as invalid input", http.StatusNotFound, "bolna.get_execution", map[string]any{"execution_id": "e1"}, "invalid_input", http.StatusUnprocessableEntity},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBolnaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"failed for test-key"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: test.action, Credentials: bolnaTestCredentials, Input: test.input})
			providertest.RequireRuntimeStatus(t, err, test.code, test.wantStatus)
		})
	}
}

func TestBolnaProxy(t *testing.T) {
	t.Parallel()

	var gotAuthorization, gotPath string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization, gotPath = r.Header.Get("Authorization"), r.URL.Path
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewBolnaProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	if _, err := proxy.Proxy(providerTestContext(t), contract.ProxyRequest{Path: "/user/me", Credentials: bolnaTestCredentials}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if gotAuthorization != "Bearer test-key" || gotPath != "/user/me" {
		t.Fatalf("authorization = %q, path = %q", gotAuthorization, gotPath)
	}
}
