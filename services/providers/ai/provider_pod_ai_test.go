package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const podAITestCredentials = `{"apiKey":"test-key"}`

func newPodAITestExecutor(t *testing.T, handler http.HandlerFunc) *podAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPodAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestPodAICreateOutboundCall(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotBody map[string]any
	executor := newPodAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Api-Key")
		if r.Method != http.MethodPost || r.URL.Path != "/v1/outbound/calls" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"id":"call-1","status":"queued"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pod_ai.create_outbound_call",
		Input: map[string]any{
			"target_phone_number": "+12025550100",
			"from_phone_number":   "+12025550101",
			"agent_id":            "agent-1",
			"metadata":            map[string]any{"campaign": "spring"},
		},
		Credentials: podAITestCredentials,
	})
	if err != nil {
		t.Fatalf("create_outbound_call: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("X-Api-Key = %q", gotKey)
	}
	if gotBody["target_phone_number"] != "+12025550100" || gotBody["agent_id"] != "agent-1" {
		t.Fatalf("body = %#v", gotBody)
	}
	if metadata, ok := gotBody["metadata"].(map[string]any); !ok || metadata["campaign"] != "spring" {
		t.Fatalf("metadata = %#v", gotBody["metadata"])
	}
	call := out.(map[string]any)["call"].(map[string]any)
	if call["id"] != "call-1" || call["status"] != "queued" {
		t.Fatalf("call = %#v", call)
	}
}

func TestPodAIInputValidation(t *testing.T) {
	t.Parallel()

	executor := newPodAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing target", map[string]any{"from_phone_number": "+1", "agent_id": "a"}},
		{"blank from", map[string]any{"target_phone_number": "+1", "from_phone_number": " ", "agent_id": "a"}},
		{"missing agent", map[string]any{"target_phone_number": "+1", "from_phone_number": "+2"}},
		{"metadata not object", map[string]any{"target_phone_number": "+1", "from_phone_number": "+2", "agent_id": "a", "metadata": "x"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "pod_ai.create_outbound_call", Input: test.input, Credentials: podAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestPodAIUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"error":{"message":"bad phone"}}`, "provider_error", 400},
		{"unprocessable", http.StatusUnprocessableEntity, `{"detail":"bad agent"}`, "provider_error", 400},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "provider_error", 404},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", 429},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newPodAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "pod_ai.create_outbound_call",
				Input: map[string]any{
					"target_phone_number": "+1", "from_phone_number": "+2", "agent_id": "a",
				},
				Credentials: podAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestPodAIMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"invalid json", `nope`},
		{"empty body", ``},
		{"non-object", `[]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newPodAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "pod_ai.create_outbound_call",
				Input: map[string]any{
					"target_phone_number": "+1", "from_phone_number": "+2", "agent_id": "a",
				},
				Credentials: podAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestPodAICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newPodAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "pod_ai.create_outbound_call",
			Input: map[string]any{
				"target_phone_number": "+1", "from_phone_number": "+2", "agent_id": "a",
			},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestPodAIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewPodAIExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pod_ai.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
