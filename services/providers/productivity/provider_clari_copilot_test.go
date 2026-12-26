package productivity

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const clariCopilotTestCredentials = `{"apiKey":"key","apiPassword":"password"}`

func clariCopilotTestExecutor(t *testing.T, handler http.HandlerFunc) *clariCopilotExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &clariCopilotExecutor{client: server.Client(), baseURL: server.URL}
}

func clariCopilotExecute(executor *clariCopilotExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestClariCopilotRequests(t *testing.T) {
	t.Parallel()
	var path, query string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		if r.Header.Get("X-Api-Key") != "key" || r.Header.Get("X-Api-Password") != "password" {
			t.Errorf("headers = %v", r.Header)
		}
		switch r.URL.Path {
		case "/users":
			_, _ = w.Write([]byte(`{"users":[{"id":"u1"}]}`))
		case "/v2/topics":
			_, _ = w.Write([]byte(`{"topics":[{"topic_id":"t1"}]}`))
		case "/calls":
			_, _ = w.Write([]byte(`{"calls":[{"id":"c1"}],"pagination":{"matched":1,"hasMore":false}}`))
		case "/call-details":
			_, _ = w.Write([]byte(`{"call":{"id":"c1","transcript":[]}}`))
		case "/scorecard":
			_, _ = w.Write([]byte(`{"scorecards":[],"pagination":null}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	})
	executor := &clariCopilotExecutor{client: server.Client(), baseURL: server.URL}

	out, err := clariCopilotExecute(executor, "clari_copilot.list_users", nil, clariCopilotTestCredentials)
	if err != nil || path != "/users" || out.(map[string]any)["users"] == nil {
		t.Fatalf("list users: %v %s %#v", err, path, out)
	}

	out, err = clariCopilotExecute(executor, "clari_copilot.list_topics", map[string]any{"filterModifiedGt": "2026-01-01T00:00:00Z"}, clariCopilotTestCredentials)
	if err != nil || path != "/v2/topics" || query != "filterModifiedGt=2026-01-01T00%3A00%3A00Z" {
		t.Fatalf("list topics: %v %s %s", err, path, query)
	}

	out, err = clariCopilotExecute(executor, "clari_copilot.list_calls", map[string]any{
		"limit": 5, "includeAudio": true, "filterUser": []any{"a@example.com", "b@example.com"}, "skip": 0,
	}, clariCopilotTestCredentials)
	if err != nil || path != "/calls" {
		t.Fatalf("list calls: %v %s", err, path)
	}
	if query != "filterUser=a%40example.com&filterUser=b%40example.com&includeAudio=true&limit=5&skip=0" {
		t.Fatalf("query = %s", query)
	}
	if out.(map[string]any)["pagination"].(map[string]any)["matched"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}

	if _, err = clariCopilotExecute(executor, "clari_copilot.get_call_details", map[string]any{"id": "c1", "includeVideo": false}, clariCopilotTestCredentials); err != nil {
		t.Fatalf("call details: %v", err)
	}
	if path != "/call-details" || query != "id=c1&includeVideo=false" {
		t.Fatalf("path = %s query = %s", path, query)
	}

	if _, err = clariCopilotExecute(executor, "clari_copilot.list_scorecards", map[string]any{"filterRepId": "r1"}, clariCopilotTestCredentials); err != nil {
		t.Fatalf("scorecards: %v", err)
	}
	if path != "/scorecard" || query != "filterRepId=r1" {
		t.Fatalf("path = %s query = %s", path, query)
	}
}

func TestClariCopilotInvalidInput(t *testing.T) {
	t.Parallel()
	executor := &clariCopilotExecutor{client: http.DefaultClient, baseURL: "https://rest-api.copilot.clari.com"}

	_, err := clariCopilotExecute(executor, "clari_copilot.get_call_details", map[string]any{"id": " "}, clariCopilotTestCredentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestClariCopilotUpstreamError(t *testing.T) {
	t.Parallel()
	executor := clariCopilotTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})

	_, err := clariCopilotExecute(executor, "clari_copilot.list_users", nil, clariCopilotTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if err == nil || err.Error() != "slow down" {
		t.Fatalf("err = %v", err)
	}
}

func TestClariCopilotInvalidResponse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		action string
		body   string
	}{
		{name: "invalid JSON", action: "clari_copilot.list_users", body: "not json"},
		{name: "missing users", action: "clari_copilot.list_users", body: `{"topics":[]}`},
		{name: "users wrong type", action: "clari_copilot.list_users", body: `{"users":{}}`},
		{name: "missing topics", action: "clari_copilot.list_topics", body: `{}`},
		{name: "missing calls", action: "clari_copilot.list_calls", body: `{}`},
		{name: "missing call", action: "clari_copilot.get_call_details", body: `{"id":"c1"}`},
		{name: "missing scorecards", action: "clari_copilot.list_scorecards", body: `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			executor := clariCopilotTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			})
			_, err := clariCopilotExecute(executor, tc.action, map[string]any{"id": "c1"}, clariCopilotTestCredentials)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestClariCopilotPlainTextError(t *testing.T) {
	t.Parallel()
	executor := clariCopilotTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream unavailable"))
	})
	_, err := clariCopilotExecute(executor, "clari_copilot.list_users", nil, clariCopilotTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if err == nil || err.Error() != "upstream unavailable" {
		t.Fatalf("err = %v", err)
	}
}

func TestClariCopilotCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := &clariCopilotExecutor{client: http.DefaultClient, baseURL: "https://rest-api.copilot.clari.com"}

	for _, credentials := range []string{"", `{"apiKey":"key"}`, `{"apiPassword":"password"}`, `{"apiKey":"key","apiPassword":"password"`} {
		_, err := clariCopilotExecute(executor, "clari_copilot.list_users", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
