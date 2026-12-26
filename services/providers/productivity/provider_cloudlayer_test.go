package productivity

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

const cloudlayerTestCredentials = `{"apiKey":"cl_test_secret"}`

func newCloudlayerTestExecutor(t *testing.T, handler http.HandlerFunc) *CloudlayerExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCloudlayerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCloudlayerCreateHtmlPdfJob(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotKey string
	var gotBody map[string]any
	executor := newCloudlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("X-API-Key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":"job_1","status":"pending","size":null}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudlayer.create_html_pdf_job",
		Input: map[string]any{
			"html": "PGgxPkhlbGxvPC9oMT4=", "format": "a4", "printBackground": true,
			"timeout": float64(1000), "filename": "out.pdf",
			"margin": map[string]any{"top": "10px"},
		},
		Credentials: cloudlayerTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_html_pdf_job: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v2/html/pdf" || gotKey != "cl_test_secret" {
		t.Fatalf("request = %s %s key %q", gotMethod, gotPath, gotKey)
	}
	if gotBody["html"] != "PGgxPkhlbGxvPC9oMT4=" || gotBody["format"] != "a4" ||
		gotBody["printBackground"] != true || gotBody["timeout"] != float64(1000) ||
		gotBody["filename"] != "out.pdf" {
		t.Fatalf("body = %#v", gotBody)
	}
	job := out.(map[string]any)
	if job["id"] != "job_1" || job["status"] != "pending" || job["size"] != nil {
		t.Fatalf("job = %#v", job)
	}
}

func TestCloudlayerReadAndListActions(t *testing.T) {
	t.Parallel()

	var gotPaths []string
	executor := newCloudlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPaths = append(gotPaths, r.URL.RequestURI())
		switch r.URL.Path {
		case "/v2/account":
			_, _ = io.WriteString(w, `{"uid":"u1","subscription":"price_1","subType":"limit","subActive":true,"calls":1,"callsLimit":100,"bytesTotal":10,"bytesLimit":1000,"computeTimeTotal":1,"computeTimeLimit":100,"storageUsed":0,"storageLimit":100,"totalJobs":1,"successJobs":1,"errorJobs":0}`)
		case "/v2/jobs", "/v2/assets":
			_, _ = io.WriteString(w, `[{"id":"j1","status":"success"}]`)
		default:
			_, _ = io.WriteString(w, `{"id":"j1","status":"success","params":{"url":"https://example.com"}}`)
		}
	})

	for _, tc := range []struct {
		actionID string
		input    map[string]any
		key      string
	}{
		{"cloudlayer.get_account", nil, "account"},
		{"cloudlayer.get_job", map[string]any{"jobId": "j1"}, "job"},
		{"cloudlayer.get_asset", map[string]any{"assetId": "a1"}, "asset"},
		{"cloudlayer.list_jobs", map[string]any{"limit": float64(2), "startAfterId": "j0"}, "jobs"},
		{"cloudlayer.list_assets", map[string]any{"limit": float64(3)}, "assets"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: cloudlayerTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		payload := out.(map[string]any)
		if payload[tc.key] == nil {
			t.Fatalf("%s output = %#v", tc.actionID, payload)
		}
	}
	if len(gotPaths) != 5 || !strings.Contains(gotPaths[3], "limit=2") || !strings.Contains(gotPaths[3], "startAfterId=j0") {
		t.Fatalf("paths = %#v", gotPaths)
	}
}

func TestCloudlayerCreateUrlAndTemplateJobs(t *testing.T) {
	t.Parallel()

	var gotPath string
	var gotBody map[string]any
	executor := newCloudlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":"job_2","status":"pending"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cloudlayer.create_url_pdf_job",
		Input:       map[string]any{"url": "https://example.com/page"},
		Credentials: cloudlayerTestCredentials,
	})
	if err != nil || gotPath != "/v2/url/pdf" || gotBody["url"] != "https://example.com/page" {
		t.Fatalf("url job: err=%v path=%q body=%#v", err, gotPath, gotBody)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cloudlayer.create_template_pdf_job",
		Input:       map[string]any{"template": "dGVtcGxhdGU=", "data": map[string]any{"name": "Ada"}},
		Credentials: cloudlayerTestCredentials,
	})
	if err != nil || gotPath != "/v2/template/pdf" || gotBody["template"] != "dGVtcGxhdGU=" {
		t.Fatalf("template job: err=%v path=%q body=%#v", err, gotPath, gotBody)
	}
}

func TestCloudlayerErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCloudlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/jobs/fail" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad key cl_test_secret"}`)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "cloudlayer.get_account", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudlayer.get_job", Input: map[string]any{}, Credentials: cloudlayerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudlayer.list_jobs", Input: map[string]any{"limit": float64(101)}, Credentials: cloudlayerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudlayer.create_url_pdf_job", Input: map[string]any{"url": "http://127.0.0.1/admin"}, Credentials: cloudlayerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudlayer.get_job", Input: map[string]any{"jobId": "fail"}, Credentials: cloudlayerTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cl_test_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret not redacted: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloudlayer.get_account", Credentials: cloudlayerTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
