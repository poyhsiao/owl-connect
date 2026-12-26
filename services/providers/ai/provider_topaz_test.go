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

const topazTestCredentials = `{"apiKey":"topaz-secret"}`

func newTopazTestExecutor(t *testing.T, handler http.HandlerFunc) *topazExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTopazExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTopazActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{action: "topaz.submit_image_enhancement", input: map[string]any{"imageUrl": "https://example.com/a.png"}, method: http.MethodPost, wantPath: "/image/v1/enhance/async"},
		{action: "topaz.submit_image_matting", input: map[string]any{"imageUrl": "https://example.com/a.png"}, method: http.MethodPost, wantPath: "/image/v1/matting/async"},
		{action: "topaz.get_credit_balance", method: http.MethodGet, wantPath: "/account/v1/credits/balance"},
		{action: "topaz.list_image_jobs", method: http.MethodGet, wantPath: "/image/v1/status"},
		{action: "topaz.get_image_job", input: map[string]any{"processId": "p1"}, method: http.MethodGet, wantPath: "/image/v1/status/p1"},
		{action: "topaz.get_image_download", input: map[string]any{"processId": "p1"}, method: http.MethodGet, wantPath: "/image/v1/download/p1"},
		{action: "topaz.get_image_input_download", input: map[string]any{"processId": "p1"}, method: http.MethodGet, wantPath: "/image/v1/download/input/p1"},
		{action: "topaz.cancel_image_job", input: map[string]any{"processId": "p1"}, method: http.MethodDelete, wantPath: "/image/v1/cancel/p1"},
		{action: "topaz.delete_image_job_status", input: map[string]any{"processId": "p1"}, method: http.MethodDelete, wantPath: "/image/v1/status/p1"},
		{action: "topaz.delete_all_image_job_statuses", method: http.MethodDelete, wantPath: "/image/v1/status"},
		{action: "topaz.estimate_image", input: map[string]any{"category": "Enhance", "input_width": 100}, method: http.MethodPost, wantPath: "/image/v1/estimate"},
		{action: "topaz.estimate_generative_image", input: map[string]any{"category": "Enhance"}, method: http.MethodPost, wantPath: "/image/v1/estimate-gen"},
		{action: "topaz.estimate_images_bulk", input: map[string]any{"requests": []any{map[string]any{"category": "Enhance"}}}, method: http.MethodPost, wantPath: "/image/v1/estimate-bulk"},
		{action: "topaz.get_video_system_status", method: http.MethodGet, wantPath: "/video/status"},
		{action: "topaz.create_video_request", input: map[string]any{"source": map[string]any{"container": "MP4"}}, method: http.MethodPost, wantPath: "/video/"},
		{action: "topaz.accept_video_request", input: map[string]any{"requestId": "r1"}, method: http.MethodPatch, wantPath: "/video/r1/accept"},
		{action: "topaz.complete_video_upload", input: map[string]any{"requestId": "r1"}, method: http.MethodPatch, wantPath: "/video/r1/complete-upload/"},
		{action: "topaz.estimate_video_cancellation", input: map[string]any{"requestId": "r1"}, method: http.MethodGet, wantPath: "/video/r1/cancel-estimate"},
		{action: "topaz.delete_video_files", input: map[string]any{"requestId": "r1"}, method: http.MethodDelete, wantPath: "/video/r1/media"},
		{action: "topaz.get_video_request", input: map[string]any{"requestId": "r1"}, method: http.MethodGet, wantPath: "/video/r1"},
		{action: "topaz.get_video_metrics", input: map[string]any{"requestId": "r1"}, method: http.MethodGet, wantPath: "/video/r1/metrics"},
		{action: "topaz.list_video_requests", method: http.MethodGet, wantPath: "/video/history"},
		{action: "topaz.get_credit_usage", input: map[string]any{"start_date": "2026-01-01", "end_date": "2026-01-31"}, method: http.MethodGet, wantPath: "/account/v1/credit-usage"},
		{action: "topaz.submit_video_enhancement", input: map[string]any{"sourceUrl": "https://example.com/a.mp4"}, method: http.MethodPost, wantPath: "/video/express"},
		{action: "topaz.get_video_job", input: map[string]any{"requestId": "r1"}, method: http.MethodGet, wantPath: "/video/r1/status"},
		{action: "topaz.cancel_video_job", input: map[string]any{"requestId": "r1"}, method: http.MethodDelete, wantPath: "/video/r1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTopazTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("X-API-Key"); got != "topaz-secret" {
					t.Errorf("X-API-Key = %q", got)
				}
				switch tc.action {
				case "topaz.estimate_images_bulk", "topaz.list_image_jobs":
					_, _ = w.Write([]byte(`[]`))
				case "topaz.cancel_image_job", "topaz.delete_all_image_job_statuses":
					w.WriteHeader(http.StatusNoContent)
				default:
					_, _ = w.Write([]byte(`{"status":"done","process_id":"p1","download_url":"https://example.com/out.png","requestId":"r1"}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: topazTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTopazImageFormAndEstimateBody(t *testing.T) {
	t.Parallel()

	executor := newTopazTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %v", err)
		}
		if got := r.FormValue("source_url"); got != "https://example.com/a.png" {
			t.Errorf("source_url = %q", got)
		}
		if got := r.FormValue("sharpen"); got != "2" {
			t.Errorf("sharpen = %q", got)
		}
		_, _ = w.Write([]byte(`{"process_id":"p1"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "topaz.submit_image_enhancement", Credentials: topazTestCredentials,
		Input: map[string]any{"imageUrl": "https://example.com/a.png", "modelSettings": map[string]any{"sharpen": 2}},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out.(map[string]any)["process_id"] != "p1" {
		t.Fatalf("output = %v", out)
	}

	estimator := newTopazTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("estimate body: %v", err)
		}
		if body["category"] != "Enhance" || body["custom"] != "yes" {
			t.Errorf("body = %v", body)
		}
		_, _ = w.Write([]byte(`{"credits":2}`))
	})
	_, err = estimator.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "topaz.estimate_image", Credentials: topazTestCredentials,
		Input: map[string]any{"category": "Enhance", "modelSettings": map[string]any{"custom": "yes"}},
	})
	if err != nil {
		t.Fatalf("estimate: %v", err)
	}
}

func TestTopazValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTopazTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"topaz-secret rejected","errorCode":"UNAUTHORIZED"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "topaz.get_credit_balance", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "topaz.submit_image_enhancement", Credentials: topazTestCredentials,
		Input: map[string]any{"modelSettings": map[string]any{"source_url": "blocked"}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "topaz.get_credit_usage", Credentials: topazTestCredentials,
		Input: map[string]any{"start_date": "2026-02-01", "end_date": "2026-01-01"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "topaz.get_credit_balance", Credentials: topazTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "topaz-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "topaz.unknown", Credentials: topazTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
