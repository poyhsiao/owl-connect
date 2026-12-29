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

const mem0TestCredentials = `{"apiKey":"m0-secret"}`

func TestMem0ExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMem0Executor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, credentials string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"mem0.add_memories", http.MethodPost, "/v1/memories/", map[string]any{"memory": "likes tea", "user_id": "u1"}, `{"results":[]}`},
		{"mem0.get_memories", http.MethodPost, "/v2/memories/", map[string]any{"page": 1, "page_size": 10}, `{"results":[]}`},
		{"mem0.search_memories", http.MethodPost, "/v2/memories/search/", map[string]any{"query": "tea"}, `{"results":[]}`},
		{"mem0.get_memory", http.MethodGet, "/v1/memories/m1/", map[string]any{"memory_id": "m1"}, `{"id":"m1"}`},
		{"mem0.update_memory", http.MethodPut, "/v1/memories/m1/", map[string]any{"memory_id": "m1", "text": "new"}, `{"id":"m1"}`},
		{"mem0.get_memory_history", http.MethodGet, "/v1/memories/m1/history/", map[string]any{"memory_id": "m1"}, `{"results":[]}`},
		{"mem0.get_events", http.MethodGet, "/v1/events/", map[string]any{"page": 1}, `{"count":1}`},
		{"mem0.get_event", http.MethodGet, "/v1/event/e1/", map[string]any{"event_id": "e1"}, `{"event_id":"e1"}`},
		{"mem0.get_users", http.MethodGet, "/v1/entities/", map[string]any{"org_id": "o1", "project_id": "p1"}, `{"results":[]}`},
	}
	for _, tc := range cases {
		status, body = http.StatusOK, tc.response
		if _, err := execute(tc.action, mem0TestCredentials, tc.input); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if lastRequest.Method != tc.method || lastRequest.URL.Path != tc.path || lastRequest.Header.Get("Authorization") != "Token m0-secret" {
			t.Fatalf("%s = %s %s auth %s", tc.action, lastRequest.Method, lastRequest.URL.Path, lastRequest.Header.Get("Authorization"))
		}
		if tc.action == "mem0.search_memories" && !strings.Contains(lastBody, `"query":"tea"`) {
			t.Fatalf("search_memories body = %s", lastBody)
		}
	}

	status, body = http.StatusOK, `{"message":"ok"}`
	out, err := execute("mem0.delete_memory", mem0TestCredentials, map[string]any{"memory_id": "m1"})
	if err != nil {
		t.Fatalf("delete_memory: %v", err)
	}
	if lastRequest.Method != http.MethodDelete || lastRequest.URL.Path != "/v1/memories/m1/" {
		t.Fatalf("delete_memory = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	result, _ := out.(map[string]any)
	if result["memory_id"] != "m1" || result["deleted"] != true {
		t.Fatalf("delete_memory = %#v", result)
	}

	status, body = http.StatusUnauthorized, `{"detail":"bad token m0-secret"}`
	_, err = execute("mem0.get_events", mem0TestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "m0-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"detail":"slow"}`
	_, err = execute("mem0.get_events", mem0TestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("mem0.get_events", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("mem0.add_memories", mem0TestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("mem0.search_memories", mem0TestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("mem0.update_memory", mem0TestCredentials, map[string]any{"memory_id": "m1"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("mem0.get_users", mem0TestCredentials, map[string]any{"org_id": "o1"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("mem0.get_memory", mem0TestCredentials, map[string]any{"memory_id": "   "})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
