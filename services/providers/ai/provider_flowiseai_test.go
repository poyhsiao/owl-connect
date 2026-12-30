package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func aiPrivateNetworkContext() context.Context {
	return contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})
}

func flowiseaiTestExecutor(t *testing.T, handler http.HandlerFunc) *flowiseaiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &flowiseaiExecutor{client: server.Client(), baseURL: server.URL}
}

func flowiseaiExecute(e *flowiseaiExecutor, action string, input map[string]any, credentials string) (any, error) {
	return e.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

func TestFlowiseAIExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, auth string
	var body map[string]any
	e := flowiseaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, auth = r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(`{"text":"answer","chatId":"c1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"cf-1","name":"Support","deployed":true,"isPublic":false,"type":"CHATFLOW","apikeyid":null,"createdDate":"2026-01-01T00:00:00Z","updatedDate":"2026-01-01T00:00:00Z"}`))
	})
	credentials := `{"apiKey":"flow-key","baseUrl":"http://example.test/api/v1","chatflowId":"cf-1"}`

	out, err := flowiseaiExecute(e, "flowiseai.get_chatflow", nil, credentials)
	if err != nil || method != http.MethodGet || path != "/chatflows/apikey/flow-key" || auth != "Bearer flow-key" {
		t.Fatalf("get_chatflow: %v %s %s %s", err, method, path, auth)
	}
	if out.(map[string]any)["chatflow"].(map[string]any)["id"] != "cf-1" {
		t.Fatalf("chatflow = %#v", out)
	}

	out, err = flowiseaiExecute(e, "flowiseai.send_message", map[string]any{
		"question": "hi",
		"history":  []any{map[string]any{"role": "userMessage", "content": "hello"}},
	}, credentials)
	if err != nil || method != http.MethodPost || path != "/prediction/cf-1" || body["question"] != "hi" {
		t.Fatalf("send_message: %v %s %s %#v", err, method, path, body)
	}
	if out.(map[string]any)["text"] != "answer" || out.(map[string]any)["chatId"] != "c1" {
		t.Fatalf("prediction = %#v", out)
	}
}

func TestFlowiseAIExecutorValidation(t *testing.T) {
	t.Parallel()
	e := flowiseaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	credentials := `{"apiKey":"flow-key","baseUrl":"http://example.test/api/v1","chatflowId":"cf-1"}`
	_, err := flowiseaiExecute(e, "flowiseai.unknown", nil, credentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		input map[string]any
	}{
		{},
		{input: map[string]any{"question": "hi", "history": []any{map[string]any{"role": "bad", "content": "x"}}}},
		{input: map[string]any{"question": "hi", "humanInput": map[string]any{"type": "bad"}}},
	} {
		_, err = flowiseaiExecute(e, "flowiseai.send_message", tc.input, credentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, creds := range []string{
		`{"apiKey":"flow-key"}`,
		`{"apiKey":"flow-key","baseUrl":"ftp://example.test"}`,
		`{"apiKey":"flow-key","baseUrl":"http://example.test?x=1"}`,
	} {
		_, err = flowiseaiExecute(e, "flowiseai.get_chatflow", nil, creds)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	blocked := &flowiseaiExecutor{client: http.DefaultClient}
	_, err = blocked.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "flowiseai.get_chatflow", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestFlowiseAIExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := flowiseaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid flow-key"}`))
	})
	credentials := `{"apiKey":"flow-key","baseUrl":"http://example.test/api/v1"}`
	_, err := flowiseaiExecute(e, "flowiseai.get_chatflow", nil, credentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "flow-key") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := flowiseaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = flowiseaiExecute(e429, "flowiseai.get_chatflow", nil, credentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)
}

func TestFlowiseAIExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := flowiseaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "flowiseai.get_chatflow", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
