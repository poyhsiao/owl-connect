package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func agentMailTestExecutor(t *testing.T) (*agentMailExecutor, *string, *string, *string, *string, *int) {
	t.Helper()
	status := http.StatusOK
	lastMethod, lastPath, lastQuery, lastBody := "", "", "", ""
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"inbox_id":"i1","organization_id":"org_1"}`)
	})

	return &agentMailExecutor{client: server.Client(), apiURL: server.URL}, &lastMethod, &lastPath, &lastQuery, &lastBody, &status
}

func TestAgentMailOperations(t *testing.T) {
	t.Parallel()
	executor, lastMethod, lastPath, _, _, _ := agentMailTestExecutor(t)
	credentials := `{"apiKey":"am_key"}`
	ctx := context.Background()

	if len(agentMailOperations) != 102 {
		t.Fatalf("operations = %d, want 102", len(agentMailOperations))
	}
	seen := map[string]bool{}
	for _, operation := range agentMailOperations {
		if seen[operation.Name] {
			t.Fatalf("duplicate operation %q", operation.Name)
		}
		seen[operation.Name] = true
		input := map[string]any{}
		expectedPath := operation.Path
		for _, field := range operation.PathParams {
			value := "id-" + field
			input[field] = value
			expectedPath = strings.ReplaceAll(expectedPath, "{"+field+"}", value)
		}
		out, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID:    "agent_mail." + operation.Name,
			Input:       input,
			Credentials: credentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", operation.Name, err)
		}
		if *lastMethod != operation.Method || *lastPath != expectedPath {
			t.Fatalf("%s request = %s %s, want %s %s", operation.Name, *lastMethod, *lastPath, operation.Method, expectedPath)
		}
		if operation.Method == http.MethodDelete {
			record := out.(map[string]any)
			if record["deleted"] != true {
				t.Fatalf("%s delete output = %#v", operation.Name, record)
			}
			for _, field := range operation.DeleteIDFields {
				if record[field] != input[field] {
					t.Fatalf("%s delete field %s = %#v, want %#v", operation.Name, field, record[field], input[field])
				}
			}
		}
	}
}

func TestAgentMailRequestShaping(t *testing.T) {
	t.Parallel()
	executor, lastMethod, lastPath, lastQuery, lastBody, _ := agentMailTestExecutor(t)
	credentials := `{"apiKey":"am_key"}`
	ctx := context.Background()

	_, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "agent_mail.list_inbox_threads",
		Input: map[string]any{
			"inbox_id":   "inbox/1",
			"limit":      float64(5),
			"ascending":  true,
			"page_token": "tok",
			"labels":     []any{"a", "b"},
			"senders":    []any{"x@example.com", ""},
			"subject":    []any{"hello"},
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list inbox threads: %v", err)
	}
	if *lastMethod != http.MethodGet || *lastPath != "/v0/inboxes/inbox%2F1/threads" {
		t.Fatalf("request = %s %s", *lastMethod, *lastPath)
	}
	wantQuery := url.Values{
		"limit":      {"5"},
		"ascending":  {"true"},
		"page_token": {"tok"},
		"labels":     {"a", "b"},
		"senders":    {"x@example.com"},
		"subject":    {"hello"},
	}.Encode()
	if *lastQuery != wantQuery {
		t.Fatalf("query = %q, want %q", *lastQuery, wantQuery)
	}
	if *lastBody != "" {
		t.Fatalf("GET body = %q", *lastBody)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "agent_mail.send_message",
		Input: map[string]any{
			"inbox_id": "i1",
			"to":       []any{"a@example.com"},
			"subject":  "hi",
			"text":     "hello",
			"labels":   []any{"l1"},
			"attachments": []any{
				map[string]any{"filename": "a.txt", "content": "aGk="},
			},
			"headers": map[string]any{"X-Test": "1"},
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("send message: %v", err)
	}
	if *lastMethod != http.MethodPost || *lastPath != "/v0/inboxes/i1/messages/send" {
		t.Fatalf("send request = %s %s", *lastMethod, *lastPath)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(*lastBody), &body); err != nil {
		t.Fatalf("send body: %v", err)
	}
	if body["subject"] != "hi" || body["text"] != "hello" || body["to"].([]any)[0] != "a@example.com" ||
		body["labels"].([]any)[0] != "l1" || body["headers"].(map[string]any)["X-Test"] != "1" {
		t.Fatalf("send body = %#v", body)
	}
	if _, ok := body["inbox_id"]; ok {
		t.Fatalf("send body leaked path param: %#v", body)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "agent_mail.delete_thread",
		Input:       map[string]any{"thread_id": "t1", "permanent": true},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("delete thread: %v", err)
	}
	if *lastMethod != http.MethodDelete || *lastPath != "/v0/threads/t1" || *lastQuery != "permanent=true" {
		t.Fatalf("delete request = %s %s?%s", *lastMethod, *lastPath, *lastQuery)
	}
}

func TestAgentMailErrors(t *testing.T) {
	t.Parallel()
	executor, _, _, _, _, status := agentMailTestExecutor(t)
	credentials := `{"apiKey":"am_key"}`
	ctx := context.Background()

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agent_mail.get_inbox", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, credential := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agent_mail.list_inboxes", Input: map[string]any{}, Credentials: credential})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agent_mail.unknown", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	*status = http.StatusNotFound
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agent_mail.get_inbox", Input: map[string]any{"inbox_id": "i1"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agent_mail.list_inboxes", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusBadRequest, "provider_error"},
		{http.StatusInternalServerError, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
	} {
		*status = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "agent_mail.list_inboxes", Input: map[string]any{}, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAgentMailIdentity(t *testing.T) {
	t.Parallel()
	executor, _, lastPath, _, _, status := agentMailTestExecutor(t)

	identity, err := executor.QueryIdentity(context.Background(), `{"apiKey":"am_key"}`)
	if err != nil || identity != "agent_mail:org_1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	if *lastPath != "/v0/auth/me" {
		t.Fatalf("identity request = %s", *lastPath)
	}

	for _, forbidden := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		*status = forbidden
		_, err = executor.QueryIdentity(context.Background(), `{"apiKey":"am_key"}`)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
