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

const jimengTestCredentials = `{"accessKeyId":"test-ak","secretAccessKey":"test-sk","sessionToken":"test-sts"}`

func newJimengTestExecutor(t *testing.T, handler http.HandlerFunc) *jimengExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewJimengAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestJimengAIActions(t *testing.T) {
	t.Parallel()
	var seenActions []string
	var seenBody map[string]any
	executor := newJimengTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != jimengAPIHost {
			t.Errorf("host = %q, want %q", r.Host, jimengAPIHost)
		}
		action := r.URL.Query().Get("Action")
		seenActions = append(seenActions, action)
		if r.Header.Get("x-security-token") != "test-sts" || !strings.HasPrefix(r.Header.Get("authorization"), "HMAC-SHA256 Credential=test-ak/") {
			t.Errorf("missing signed headers: %v", r.Header)
		}
		raw, _ := io.ReadAll(r.Body)
		if r.Header.Get("x-content-sha256") != jimengSHA256Hex(string(raw)) {
			t.Errorf("content sha256 mismatch")
		}
		_ = json.Unmarshal(raw, &seenBody)
		w.Header().Set("content-type", "application/json")
		switch action {
		case jimengSubmitAction:
			_, _ = w.Write([]byte(`{"code":10000,"task_id":"task-1","request_id":"req-1","message":"ok"}`))
		case jimengResultAction:
			if seenBody["req_key"] == "jimeng_t2i_v40" {
				_, _ = w.Write([]byte(`{"code":10000,"data":{"status":"done","image_urls":["https://img.example/1.png"],"binary_data_base64":"secret-base64"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":10000,"data":{"status":"done","video_url":"https://video.example/1.mp4"}}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{action: "jimeng_ai.submit_image_generation_4_0", input: map[string]any{"prompt": "cat", "logo_info": map[string]any{"add_logo": true}}, key: "task_id"},
		{action: "jimeng_ai.get_image_generation_4_0_result", input: map[string]any{"task_id": "task-1"}, key: "image_urls"},
		{action: "jimeng_ai.submit_smart_upscale", input: map[string]any{"image_url": "https://img.example/a.png"}, key: "task_id"},
		{action: "jimeng_ai.get_smart_upscale_result", input: map[string]any{"task_id": "task-1"}, key: "status"},
		{action: "jimeng_ai.submit_text_to_image_3_1", input: map[string]any{"prompt": "cat"}, key: "task_id"},
		{action: "jimeng_ai.get_text_to_image_3_1_result", input: map[string]any{"task_id": "task-1"}, key: "status"},
		{action: "jimeng_ai.submit_video_generation_3_0_pro", input: map[string]any{"prompt": "cat"}, key: "task_id"},
		{action: "jimeng_ai.get_video_generation_3_0_pro_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_video_generation_3_0_720p", input: map[string]any{"prompt": "cat"}, key: "task_id"},
		{action: "jimeng_ai.get_video_generation_3_0_720p_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_video_generation_3_0_1080p", input: map[string]any{"prompt": "cat"}, key: "task_id"},
		{action: "jimeng_ai.get_video_generation_3_0_1080p_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_image_to_video_first_frame_3_0_720p", input: map[string]any{"image_urls": []any{"https://img.example/a.png"}}, key: "task_id"},
		{action: "jimeng_ai.get_image_to_video_first_frame_3_0_720p_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_image_to_video_first_tail_frame_3_0_720p", input: map[string]any{"image_urls": []any{"https://img.example/a.png"}}, key: "task_id"},
		{action: "jimeng_ai.get_image_to_video_first_tail_frame_3_0_720p_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_image_to_video_first_frame_3_0_1080p", input: map[string]any{"image_urls": []any{"https://img.example/a.png"}}, key: "task_id"},
		{action: "jimeng_ai.get_image_to_video_first_frame_3_0_1080p_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_image_to_video_first_tail_frame_3_0_1080p", input: map[string]any{"image_urls": []any{"https://img.example/a.png"}}, key: "task_id"},
		{action: "jimeng_ai.get_image_to_video_first_tail_frame_3_0_1080p_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_smart_video_agent_1_0", input: map[string]any{"prompt": "cat"}, key: "task_id"},
		{action: "jimeng_ai.get_smart_video_agent_1_0_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_smart_video_agent_2_0_with_reference", input: map[string]any{"prompt": "cat"}, key: "task_id"},
		{action: "jimeng_ai.get_smart_video_agent_2_0_with_reference_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_smart_video_agent_2_0_without_reference", input: map[string]any{"prompt": "cat"}, key: "task_id"},
		{action: "jimeng_ai.get_smart_video_agent_2_0_without_reference_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
		{action: "jimeng_ai.submit_marketing_video_agent", input: map[string]any{"product_name": "Widget"}, key: "task_id"},
		{action: "jimeng_ai.get_marketing_video_agent_result", input: map[string]any{"task_id": "task-1"}, key: "video_url"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: jimengTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record[tc.key] == nil {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
			if record["raw"] != nil {
				rawMap, _ := record["raw"].(map[string]any)
				if _, exists := rawMap["binary_data_base64"]; exists {
					t.Fatalf("base64 payload was not stripped: %#v", record)
				}
			}
		})
	}
	if len(seenActions) != len(cases) || seenActions[0] != jimengSubmitAction {
		t.Fatalf("seen actions = %v", seenActions)
	}
}

func TestJimengAIValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newJimengTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"code":10000,"task_id":"task-1"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jimeng_ai.submit_text_to_image_3_0", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jimeng_ai.submit_text_to_image_3_0", Credentials: `{"accessKeyId":"a"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jimeng_ai.unknown", Credentials: jimengTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jimeng_ai.get_text_to_image_3_0_result", Credentials: jimengTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "jimeng_ai.submit_video_generation_3_0_pro", Credentials: jimengTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	authErr := newJimengTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"message":"test-sk SignatureDoesNotMatch"}`))
	})
	_, err = authErr.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jimeng_ai.submit_text_to_image_3_0", Credentials: jimengTestCredentials, Input: map[string]any{"prompt": "cat"},
	})
	if err == nil || strings.Contains(err.Error(), "test-sk") {
		t.Fatalf("error leaked secret: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	rateLimited := newJimengTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"code":50429,"message":"quota exceeded"}`))
	})
	_, err = rateLimited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jimeng_ai.submit_text_to_image_3_0", Credentials: jimengTestCredentials, Input: map[string]any{"prompt": "cat"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newJimengTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jimeng_ai.submit_text_to_image_3_0", Credentials: jimengTestCredentials, Input: map[string]any{"prompt": "cat"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
