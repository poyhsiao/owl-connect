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

func customgptTestExecutor(t *testing.T, handler http.HandlerFunc) *customgptExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCustomgptExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func customgptExecute(executor *customgptExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCustomgptExecutorReads(t *testing.T) {
	t.Parallel()
	var requests []string
	var authorization string
	executor := customgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		authorization = r.Header.Get("Authorization")
		if strings.Contains(r.URL.Path, "/pages") {
			_, _ = io.WriteString(w, `{"data":{"pages":{"data":[{"id":1}],"current_page":1,"last_page":1},"project":{"id":7}}}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/messages") {
			_, _ = io.WriteString(w, `{"data":{"data":[{"id":5}]}}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/conversations") && r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"data":{"data":[{"id":3}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"data":[{"id":7}],"current_page":1}}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := customgptExecute(executor, "customgpt.list_agents", map[string]any{"page": float64(1)}, credentials)
	if err != nil {
		t.Fatalf("list_agents: %v", err)
	}
	if len(out.(map[string]any)["agents"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
	if _, err := customgptExecute(executor, "customgpt.get_agent", map[string]any{"projectId": float64(7)}, credentials); err != nil {
		t.Fatalf("get_agent: %v", err)
	}
	if _, err := customgptExecute(executor, "customgpt.list_conversations", map[string]any{"projectId": float64(7)}, credentials); err != nil {
		t.Fatalf("list_conversations: %v", err)
	}
	if _, err := customgptExecute(executor, "customgpt.list_messages", map[string]any{
		"projectId": float64(7), "sessionId": "s-1",
	}, credentials); err != nil {
		t.Fatalf("list_messages: %v", err)
	}
	out, err = customgptExecute(executor, "customgpt.list_documents", map[string]any{"projectId": float64(7)}, credentials)
	if err != nil {
		t.Fatalf("list_documents: %v", err)
	}
	if len(out.(map[string]any)["documents"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	want := "GET /api/v1/projects?page=1,GET /api/v1/projects/7,GET /api/v1/projects/7/conversations," +
		"GET /api/v1/projects/7/conversations/s-1/messages,GET /api/v1/projects/7/pages"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCustomgptExecutorCreateConversationAndSendMessage(t *testing.T) {
	t.Parallel()
	var requests []string
	var contentType, body string
	executor := customgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		contentType = r.Header.Get("Content-Type")
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		if strings.Contains(r.URL.Path, "/messages") {
			_, _ = io.WriteString(w, `{"data":{"id":9,"openai_response":"hello","citations":[]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"id":3,"session_id":"s-1"}}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := customgptExecute(executor, "customgpt.create_conversation", map[string]any{
		"projectId": float64(7), "name": "Chat",
	}, credentials)
	if err != nil {
		t.Fatalf("create_conversation: %v", err)
	}
	if out.(map[string]any)["sessionId"] != "s-1" {
		t.Fatalf("output = %#v", out)
	}
	out, err = customgptExecute(executor, "customgpt.send_message", map[string]any{
		"projectId": float64(7), "sessionId": "s-1", "prompt": "hi",
		"labels": []any{"docs"},
	}, credentials)
	if err != nil {
		t.Fatalf("send_message: %v", err)
	}
	if out.(map[string]any)["messageId"] != float64(9) || out.(map[string]any)["response"] != "hello" {
		t.Fatalf("output = %#v", out)
	}
	if !strings.HasPrefix(contentType, "multipart/form-data;") || !strings.Contains(body, `name="prompt"`) || !strings.Contains(body, "labels[0][]") {
		t.Fatalf("content-type=%q body=%q", contentType, body)
	}
	want := "POST /api/v1/projects/7/conversations,POST /api/v1/projects/7/conversations/s-1/messages"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCustomgptExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := customgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"customgpt.get_agent", map[string]any{}},
		{"customgpt.get_agent", map[string]any{"projectId": "7"}},
		{"customgpt.list_messages", map[string]any{"projectId": float64(7)}},
		{"customgpt.list_messages", map[string]any{"projectId": float64(7), "sessionId": ".."}},
		{"customgpt.send_message", map[string]any{"projectId": float64(7), "sessionId": "s-1"}},
		{"customgpt.unknown", nil},
	} {
		_, err := customgptExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "customgpt.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCustomgptExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := customgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := customgptExecute(executor, "customgpt.list_agents", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCustomgptExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"invalid"}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := customgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := customgptExecute(executor, "customgpt.list_agents", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
