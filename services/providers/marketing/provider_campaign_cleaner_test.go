package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const campaignCleanerTestCredentials = `{"apiKey":"secret"}`

func newCampaignCleanerTestExecutor(t *testing.T, handler http.HandlerFunc) *campaignCleanerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCampaignCleanerExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCampaignCleanerSendCampaign(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newCampaignCleanerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/send_campaign" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("x-cc-api-key"); got != "secret" {
			t.Errorf("x-cc-api-key = %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"campaign":{"id":"camp-1"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "campaign_cleaner.send_campaign", Credentials: campaignCleanerTestCredentials,
		Input: map[string]any{
			"campaign_html":   "<html></html>",
			"campaign_name":   "Spring",
			"inline_css":      true,
			"image_max_width": float64(600),
			"surrounding_div": map[string]any{"max_width": float64(640), "text_align": "center"},
			"custom_info":     "ticket-1",
		},
	})
	if err != nil {
		t.Fatalf("send_campaign: %v", err)
	}
	payload := body["send_campaign"].(map[string]any)
	if payload["campaign_html"] != "<html></html>" || payload["campaign_name"] != "Spring" {
		t.Fatalf("body = %#v", payload)
	}
	if payload["inline_css"] != true || payload["set_image_max_width"] != float64(600) {
		t.Fatalf("body = %#v", payload)
	}
	div := payload["surrounding_div"].(map[string]any)
	if div["max_width"] != float64(640) || div["text_align"] != "center" {
		t.Fatalf("surrounding_div = %#v", div)
	}
	if _, ok := payload["remove_comments"]; ok {
		t.Fatalf("body included absent field: %#v", payload)
	}
	if out.(map[string]any)["campaign"].(map[string]any)["id"] != "camp-1" {
		t.Fatalf("output = %#v", out)
	}
}

func TestCampaignCleanerGetCampaignStatus(t *testing.T) {
	t.Parallel()

	executor := newCampaignCleanerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/get_campaign_status" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"campaign_status":{"id":"c-1","campaign_name":"Spring","status":"completed","date_added":"2026-01-01"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "campaign_cleaner.get_campaign_status", Credentials: campaignCleanerTestCredentials,
		Input: map[string]any{"campaign_id": "c-1"},
	})
	if err != nil {
		t.Fatalf("get_campaign_status: %v", err)
	}
	status := out.(map[string]any)["campaign_status"].(map[string]any)
	if status["id"] != "c-1" || status["status"] != "completed" {
		t.Fatalf("status = %#v", status)
	}
}

func TestCampaignCleanerGetCredits(t *testing.T) {
	t.Parallel()

	executor := newCampaignCleanerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/get_credits" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"credits":"12.5"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "campaign_cleaner.get_credits", Credentials: campaignCleanerTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_credits: %v", err)
	}
	if out.(map[string]any)["credits"] != float64(12.5) {
		t.Fatalf("output = %#v", out)
	}
}

func TestCampaignCleanerPdfAnalysis(t *testing.T) {
	t.Parallel()

	pdf := []byte("%PDF-1.4 report")
	var uploadedName, uploadedMime string
	var uploadedBody []byte
	executor := newCampaignCleanerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/get_campaign_pdf_analysis" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("accept"); got != "application/pdf" {
			t.Errorf("accept = %q", got)
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="report.pdf"`)
		_, _ = w.Write(pdf)
	})
	executor.upload = func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		uploadedName, uploadedMime, uploadedBody = filename, mimeType, body
		return &models.FileRecord{ID: 7, Filename: filename, Size: int64(len(body))}, nil
	}

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "campaign_cleaner.get_campaign_pdf_analysis", Credentials: campaignCleanerTestCredentials,
		Input: map[string]any{"campaign_id": "c-1"},
	})
	if err != nil {
		t.Fatalf("get_campaign_pdf_analysis: %v", err)
	}
	if uploadedName != "report.pdf" || uploadedMime != "application/pdf" || string(uploadedBody) != string(pdf) {
		t.Fatalf("upload = %q %q %q", uploadedName, uploadedMime, uploadedBody)
	}
	content := out.(map[string]any)["content"].(map[string]any)
	if content["fileId"] != "7" || content["downloadUrl"] != "/v1/files/7" ||
		content["sizeBytes"] != len(pdf) || content["mimeType"] != "application/pdf" {
		t.Fatalf("content = %#v", content)
	}
}

func TestCampaignCleanerPdfAnalysisRequiresUpload(t *testing.T) {
	t.Parallel()

	executor := newCampaignCleanerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "campaign_cleaner.get_campaign_pdf_analysis", Credentials: campaignCleanerTestCredentials,
		Input: map[string]any{"campaign_id": "c-1"},
	})
	providertest.RequireRuntimeStatus(t, err, "policy_denied", http.StatusForbidden)
}

func TestCampaignCleanerInputErrors(t *testing.T) {
	t.Parallel()

	executor := newCampaignCleanerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"send missing html", "campaign_cleaner.send_campaign", map[string]any{"campaign_name": "Spring"}},
		{"send missing name", "campaign_cleaner.send_campaign", map[string]any{"campaign_html": "<p></p>"}},
		{"status missing id", "campaign_cleaner.get_campaign_status", nil},
		{"non-integer image width", "campaign_cleaner.send_campaign", map[string]any{
			"campaign_html": "<p></p>", "campaign_name": "Spring", "image_max_width": "wide",
		}},
		{"delete missing id", "campaign_cleaner.delete_campaign", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: campaignCleanerTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestCampaignCleanerUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		code   string
		want   int
	}{
		{http.StatusBadRequest, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			executor := newCampaignCleanerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, `{"error":{"message":"upstream rejected"}}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "campaign_cleaner.get_credits", Credentials: campaignCleanerTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestCampaignCleanerCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCampaignCleanerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "campaign_cleaner.get_credits", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
