package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newVoiceflowTestExecutor(t *testing.T, handler http.HandlerFunc) *voiceflowExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVoiceflowExecutor()
	executor.client, executor.baseURL, executor.realtimeURL, executor.override = server.Client(), server.URL, server.URL, true
	return executor
}

func voiceflowExecute(executor *voiceflowExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

type voiceflowRequest struct {
	path, auth, method, body string
}

func TestVoiceflowActions(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var last voiceflowRequest
	executor := newVoiceflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		last = voiceflowRequest{r.URL.Path, r.Header.Get("Authorization"), r.Method, string(body)}
		mu.Unlock()
		switch r.URL.Path {
		case "/v4/project/proj-1/environment/main/session":
			_, _ = w.Write([]byte(`{"sessionKey":"sk-1"}`))
		case "/v4/interact":
			_, _ = w.Write([]byte(`{"traces":[{"type":"speak"}]}`))
		case "/knowledge-base/query":
			_, _ = w.Write([]byte(`{"type":"completion","model":"m1","output":"answer","duration":1.5,"tokens":7,"chunks":["c1"]}`))
		default:
			_, _ = w.Write([]byte(`{"data":[{"id":"e1","name":"Main","alias":"main","isMain":true,"trafficPercentage":100}]}`))
		}
	})
	get := func() voiceflowRequest { mu.Lock(); defer mu.Unlock(); return last }
	const creds = `{"apiKey":"vf-secret","projectId":"proj-1"}`

	out, err := voiceflowExecute(executor, "voiceflow.start_session", map[string]any{"userId": "u1"}, creds)
	if err != nil {
		t.Fatalf("start_session: %v", err)
	}
	if got := get(); got.method != http.MethodPost || got.auth != "vf-secret" || !strings.Contains(got.body, `"userID":"u1"`) {
		t.Fatalf("request = %#v", got)
	}
	if out.(map[string]any)["sessionKey"] != "sk-1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = voiceflowExecute(executor, "voiceflow.interact", map[string]any{
		"sessionKey": "sk-1", "action": map[string]any{"type": "text", "payload": "hi"},
	}, creds)
	if err != nil {
		t.Fatalf("interact: %v", err)
	}
	if got := get(); got.path != "/v4/interact" || got.auth != "sk-1" {
		t.Fatalf("request = %#v", got)
	}
	traces, _ := out.(map[string]any)["traces"].([]any)
	if len(traces) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = voiceflowExecute(executor, "voiceflow.query_knowledge_base", map[string]any{"question": "what?"}, creds)
	if err != nil {
		t.Fatalf("query_knowledge_base: %v", err)
	}
	if got := get(); got.path != "/knowledge-base/query" || !strings.Contains(got.body, `"projectID":"proj-1"`) {
		t.Fatalf("request = %#v", got)
	}
	if out.(map[string]any)["output"] != "answer" {
		t.Fatalf("out = %#v", out)
	}

	out, err = voiceflowExecute(executor, "voiceflow.list_environments", nil, creds)
	if err != nil {
		t.Fatalf("list_environments: %v", err)
	}
	if got := get(); got.path != "/v1alpha1/project/proj-1/environments" || got.method != http.MethodGet {
		t.Fatalf("request = %#v", got)
	}
	envs, _ := out.(map[string]any)["environments"].([]any)
	if len(envs) != 1 {
		t.Fatalf("out = %#v", out)
	}
}

func TestVoiceflowValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newVoiceflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad vf-secret"}`))
	})
	const creds = `{"apiKey":"vf-secret","projectId":"proj-1"}`
	_, err := voiceflowExecute(executor, "voiceflow.interact", map[string]any{"sessionKey": "sk-1"}, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = voiceflowExecute(executor, "voiceflow.start_session", map[string]any{"userId": "u1"}, `{"apiKey":"vf-secret"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = voiceflowExecute(executor, "voiceflow.list_environments", nil, creds)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "vf-secret") {
		t.Fatalf("credential leaked in %v", err)
	}
}
