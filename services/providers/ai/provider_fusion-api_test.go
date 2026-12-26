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

func fusionAPITestExecutor(t *testing.T, handler http.HandlerFunc) *fusionAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFusionAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fusionAPIExecute(executor *fusionAPIExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFusionAPISubmitAndResult(t *testing.T) {
	t.Parallel()
	var method, path, authorization string
	var body []byte
	executor := fusionAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		authorization, body = r.Header.Get("Authorization"), nil
		body, _ = io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(path, "/result/s1"):
			_, _ = io.WriteString(w, `{"success":true,"state":"completed","data":{"text":"hello"}}`)
		default:
			_, _ = io.WriteString(w, `{"success":true,"sessionID":"s1"}`)
		}
	})

	out, err := fusionAPIExecute(executor, "fusion-api.oomol_ocr_submit", map[string]any{
		"imageURL": "https://example.com/a.png", "correct": true,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if method != http.MethodPost || path != "/v1/oomol-ocr/submit" || authorization != "Bearer secret" {
		t.Fatalf("submit request = %s %s %q", method, path, authorization)
	}
	if !strings.Contains(string(body), `"imageURL":"https://example.com/a.png"`) {
		t.Fatalf("submit body = %s", body)
	}
	if out.(map[string]any)["sessionId"] != "s1" {
		t.Fatalf("submit output = %#v", out)
	}

	out, err = fusionAPIExecute(executor, "fusion-api.oomol_ocr_result", map[string]any{"sessionID": "s1"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("result: %v", err)
	}
	if method != http.MethodGet || path != "/v1/oomol-ocr/result/s1" {
		t.Fatalf("result request = %s %s", method, path)
	}
	if out.(map[string]any)["data"].(map[string]any)["text"] != "hello" {
		t.Fatalf("result output = %#v", out)
	}
}

func TestFusionAPIEnumValidation(t *testing.T) {
	t.Parallel()
	var body []byte
	executor := fusionAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/qwen-image/action/generate" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"success":true,"data":{"ok":true}}`)
	})

	out, err := fusionAPIExecute(executor, "fusion-api.qwen_image_generate", map[string]any{
		"prompt": "a cat", "model": "qwen-image-2.0",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !strings.Contains(string(body), `"prompt":"a cat"`) {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["ok"] != true {
		t.Fatalf("output = %#v", out)
	}
	_, err = fusionAPIExecute(executor, "fusion-api.qwen_image_generate", map[string]any{
		"prompt": "a cat", "model": "not-a-model",
	}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestFusionAPIAllOperationsDeclared(t *testing.T) {
	t.Parallel()
	if len(fusionAPIOperations) != 84 {
		t.Fatalf("operations = %d, want 84", len(fusionAPIOperations))
	}
	seen := map[string]bool{}
	for _, op := range fusionAPIOperations {
		if seen[op.action] {
			t.Fatalf("duplicate operation %s", op.action)
		}
		seen[op.action] = true
	}
	for _, action := range []string{"fusion-api.cosyvoice_tts_generate", "fusion-api.deepseek_ocr_recognize", "fusion-api.qwen_image_generate"} {
		if !seen[action] {
			t.Errorf("missing operation %s", action)
		}
	}
}

func TestFusionAPIValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := fusionAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	_, err := fusionAPIExecute(executor, "fusion-api.oomol_ocr_submit", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = fusionAPIExecute(executor, "fusion-api.oomol_ocr_result", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = fusionAPIExecute(executor, "fusion-api.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = fusionAPIExecute(executor, "fusion-api.oomol_ocr_submit", map[string]any{"imageURL": "https://example.com/a.png"}, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"error":"rate limit secret"}`, "rate_limited"},
		{http.StatusBadRequest, `{"error":"bad imageURL"}`, "invalid_input"},
		{http.StatusUnauthorized, `{"error":"bad secret"}`, "provider_error"},
		{http.StatusInternalServerError, `{"state":"params_error","error":"bad params"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := fusionAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := fusionAPIExecute(executor, "fusion-api.oomol_ocr_submit", map[string]any{"imageURL": "https://example.com/a.png"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
