package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHiggsfieldAIActionsAndValidation(t *testing.T) {
	t.Parallel()
	const key, secret = "hf-key", "hf-secret"
	seen := map[string]map[string]any{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Key "+key+":"+secret {
			t.Errorf("authorization = %q", got)
		}
		body := map[string]any{}
		if raw, err := io.ReadAll(r.Body); err == nil && len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		seen[r.URL.Path] = body
		switch {
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = w.Write([]byte(`{"status":"completed","request_id":"req-1","images":[{"url":"https://img"}],"video":null}`))
		case strings.HasSuffix(r.URL.Path, "/cancel"):
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{"status":"queued","request_id":"req-1"}`))
		}
	})
	executor := NewHiggsfieldAIExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + key + `","apiSecret":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "higgsfield_ai.submit_image_generation", Credentials: creds,
		Input: map[string]any{
			"prompt": "a cat", "aspectRatio": "16:9", "cameraFixed": true,
			"modelId": "higgsfield-ai/soul/standard", "arguments": map[string]any{"seed": 7},
		},
	})
	if err != nil {
		t.Fatalf("submit_image_generation: %v", err)
	}
	if out.(map[string]any)["status"] != "queued" || seen["/higgsfield-ai/soul/standard"]["prompt"] != "a cat" {
		t.Fatalf("out = %#v, body = %#v", out, seen)
	}

	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"higgsfield_ai.submit_video_generation", map[string]any{"prompt": "move", "imageUrl": "https://img"}, "/higgsfield-ai/dop/standard"},
		{"higgsfield_ai.get_request_status", map[string]any{"requestId": "req-1"}, "/requests/req-1/status"},
		{"higgsfield_ai.cancel_request", map[string]any{"requestId": "req-1"}, "/requests/req-1/cancel"},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := seen[tc.path]; !ok {
			t.Errorf("%s did not hit %s", tc.action, tc.path)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"higgsfield_ai.submit_image_generation", map[string]any{}},
		{"higgsfield_ai.submit_video_generation", map[string]any{"prompt": "move"}},
		{"higgsfield_ai.get_request_status", map[string]any{}},
		{"higgsfield_ai.submit_image_generation", map[string]any{"prompt": "a", "modelId": "/evil"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "higgsfield_ai.get_request_status", Input: map[string]any{"requestId": "req-1"}, Credentials: `{"apiKey":"` + key + `"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "higgsfield_ai.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHiggsfieldAIErrorRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hf-secret-echo"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Bad ` + secret + `"}`))
	})
	executor := NewHiggsfieldAIExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "higgsfield_ai.get_request_status",
		Credentials: `{"apiKey":"hf-key","apiSecret":"` + secret + `"}`,
		Input:       map[string]any{"requestId": "req-1"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
