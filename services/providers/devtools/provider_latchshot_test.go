package devtools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const latchshotTestCredentials = `{"apiKey":"test-key"}`

var latchshotTestPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}

type latchshotUpload struct {
	token    *models.RuntimeToken
	filename string
	body     []byte
	mimeType string
}

func newLatchshotTestExecutor(t *testing.T, handler http.HandlerFunc, upload *latchshotUpload) *latchshotExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLatchshotExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL
	if upload != nil {
		executor.upload = func(_ context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			upload.token, upload.filename, upload.body, upload.mimeType = token, filename, body, mimeType
			return &models.FileRecord{ID: 9, Filename: filename, Size: int64(len(body))}, nil
		}
	}

	return executor
}

func TestLatchshotCapturePage(t *testing.T) {
	t.Parallel()

	var method, path, authorization, accept, contentType string
	var body map[string]any
	upload := &latchshotUpload{}
	executor := newLatchshotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		authorization, accept, contentType = r.Header.Get("Authorization"), r.Header.Get("accept"), r.Header.Get("content-type")
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("content-type", "image/png")
		w.Header().Set("x-latchshot-render-ms", "42")
		w.Header().Set("x-latchshot-navigation", "complete")
		w.Header().Set("x-latchshot-fonts", "original")
		w.Header().Set("x-latchshot-scripts", "active")
		w.Header().Set("x-quota-limit", "100")
		w.Header().Set("x-quota-remaining", "99")
		w.Header().Set("x-quota-reset", "2027-01-01T00:00:00Z")
		_, _ = w.Write(latchshotTestPNG)
	}, upload)

	token := &models.RuntimeToken{}
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "latchshot.capture_page",
		Input: map[string]any{
			"url":      "https://example.com",
			"width":    float64(1280),
			"fullPage": true,
		},
		Credentials: latchshotTestCredentials,
		Token:       token,
	})
	if err != nil {
		t.Fatalf("capture_page: %v", err)
	}
	if method != http.MethodPost || path != "/v1/render" {
		t.Fatalf("request = %s %s", method, path)
	}
	if authorization != "Bearer test-key" || accept != "*/*" || contentType != "application/json" {
		t.Fatalf("headers = authorization %q, accept %q, content-type %q", authorization, accept, contentType)
	}
	if body["url"] != "https://example.com" || body["kind"] != "screenshot" || body["format"] != "png" {
		t.Fatalf("body = %#v", body)
	}
	if body["width"] != float64(1280) || body["fullPage"] != true {
		t.Fatalf("optional body fields = %#v", body)
	}
	if upload.token != token || upload.filename != "latchshot-capture.png" || upload.mimeType != "image/png" {
		t.Fatalf("upload = %#v", upload)
	}
	if !bytes.Equal(upload.body, latchshotTestPNG) {
		t.Fatalf("uploaded body = %v", upload.body)
	}

	payload := out.(map[string]any)
	file := payload["file"].(map[string]any)
	if file["fileId"] != "9" || file["downloadUrl"] != "/v1/files/9" || file["mimeType"] != "image/png" {
		t.Fatalf("file = %#v", file)
	}
	diagnostics := payload["diagnostics"].(map[string]any)
	if diagnostics["renderMs"] != int64(42) || diagnostics["navigation"] != "complete" {
		t.Fatalf("diagnostics = %#v", diagnostics)
	}
	quota := payload["quota"].(map[string]any)
	if quota["limit"] != int64(100) || quota["remaining"] != int64(99) || quota["resetAt"] != "2027-01-01T00:00:00Z" {
		t.Fatalf("quota = %#v", quota)
	}
}

func TestLatchshotCapturePagePDF(t *testing.T) {
	t.Parallel()

	upload := &latchshotUpload{}
	executor := newLatchshotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["kind"] != "pdf" || body["format"] != "pdf" {
			t.Errorf("body = %#v", body)
		}
		w.Header().Set("content-type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.4"))
	}, upload)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "latchshot.capture_page",
		Input:       map[string]any{"url": "https://example.com", "kind": "pdf"},
		Credentials: latchshotTestCredentials,
		Token:       &models.RuntimeToken{},
	})
	if err != nil {
		t.Fatalf("capture_page pdf: %v", err)
	}
	if upload.filename != "latchshot-capture.pdf" || upload.mimeType != "application/pdf" {
		t.Fatalf("upload = %#v", upload)
	}
}

func TestLatchshotCapturePageArtifactErrors(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		contentType string
		format      string
	}{
		"unsupported type": {"text/html", "png"},
		"format mismatch":  {"image/png", "pdf"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := newLatchshotTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("content-type", test.contentType)
				_, _ = w.Write(latchshotTestPNG)
			}, &latchshotUpload{})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "latchshot.capture_page",
				Input:       map[string]any{"url": "https://example.com", "format": test.format},
				Credentials: latchshotTestCredentials,
				Token:       &models.RuntimeToken{},
			})
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestLatchshotGetUsage(t *testing.T) {
	t.Parallel()

	const usage = `{
		"customer": {"name": "Acme", "plan": "trial"},
		"usage": {
			"period": "2026-12", "plan": "trial", "limit": 50, "remaining": 40,
			"resetAt": "2027-01-01T00:00:00Z", "successful": 10, "failed": 1,
			"reserved": 0, "outputBytes": 1234, "renderMs": 500, "updatedAt": null
		},
		"upgradeRequest": {
			"id": 3, "keyId": 4, "requestedPlan": "launch", "note": "please",
			"status": "new", "createdAt": "2026-12-01T00:00:00Z", "updatedAt": "2026-12-02T00:00:00Z"
		},
		"links": {
			"plans": "https://latchshot.fly.dev/#pricing",
			"requestPaidPlan": "https://latchshot.fly.dev/request",
			"requestPaidPlanDocs": "https://latchshot.fly.dev/docs/request"
		}
	}`
	var authorization, accept string
	executor := newLatchshotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization, accept = r.Header.Get("Authorization"), r.Header.Get("accept")
		if r.Method != http.MethodGet || r.URL.Path != "/v1/usage" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, usage)
	}, nil)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "latchshot.get_usage",
		Credentials: latchshotTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_usage: %v", err)
	}
	if authorization != "Bearer test-key" || accept != "application/json" {
		t.Fatalf("headers = authorization %q, accept %q", authorization, accept)
	}

	payload := out.(map[string]any)
	customer := payload["customer"].(map[string]any)
	if customer["name"] != "Acme" || customer["plan"] != "trial" {
		t.Fatalf("customer = %#v", customer)
	}
	usageOut := payload["usage"].(map[string]any)
	if usageOut["limit"] != int64(50) || usageOut["period"] != "2026-12" || usageOut["updatedAt"] != nil {
		t.Fatalf("usage = %#v", usageOut)
	}
	upgrade := payload["upgradeRequest"].(map[string]any)
	if upgrade["id"] != int64(3) || upgrade["note"] != "please" || upgrade["status"] != "new" {
		t.Fatalf("upgradeRequest = %#v", upgrade)
	}
}

func TestLatchshotErrors(t *testing.T) {
	t.Parallel()

	var status int
	executor := newLatchshotTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"message":"nope"}}`)
	}, nil)

	status = http.StatusTooManyRequests
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "latchshot.get_usage", Credentials: latchshotTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusUnauthorized
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "latchshot.get_usage", Credentials: latchshotTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "latchshot.get_usage"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "latchshot.unknown", Credentials: latchshotTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestLatchshotCapturePageRequiresTransitStorage(t *testing.T) {
	t.Parallel()

	executor := newLatchshotTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "image/png")
		_, _ = w.Write(latchshotTestPNG)
	}, nil)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "latchshot.capture_page",
		Input:       map[string]any{"url": "https://example.com"},
		Credentials: latchshotTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "policy_denied")
}
