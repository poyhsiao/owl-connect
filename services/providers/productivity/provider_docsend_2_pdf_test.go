package productivity

import (
	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"testing"

	"app/models"
)

var docsend2PDFTestBytes = []byte("%PDF-1.4\nconverted document\n%%EOF\n")

type docsend2PDFUpload struct {
	token    *models.RuntimeToken
	filename string
	body     []byte
	mimeType string
}

func NewDocsend2PDFTestExecutor(t *testing.T, handler http.HandlerFunc, upload *docsend2PDFUpload) *docsend2PDFExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDocsend2PDFExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL+"/api"
	if upload != nil {
		executor.upload = func(_ context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			upload.token, upload.filename, upload.body, upload.mimeType = token, filename, body, mimeType
			return &models.FileRecord{ID: 11, Filename: filename, Size: int64(len(body))}, nil
		}
	}

	return executor
}

func docsend2PDFExecute(executor *docsend2PDFExecutor, input map[string]any, token *models.RuntimeToken) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docsend_2_pdf.convert",
		Input:    input,
		Token:    token,
	})
}

func TestDocsend2PDFConvertUploadsToTransit(t *testing.T) {
	t.Parallel()

	var method, path, accept, contentType, userAgent string
	var body map[string]any
	upload := &docsend2PDFUpload{}
	executor := NewDocsend2PDFTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		accept, contentType, userAgent = r.Header.Get("accept"), r.Header.Get("content-type"), r.Header.Get("user-agent")
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("content-type", "application/pdf")
		w.Header().Set("content-disposition", `attachment; filename="quarterly-report.pdf"`)
		w.Header().Set("content-length", strconv.Itoa(len(docsend2PDFTestBytes)))
		w.Header().Set("x-ratelimit-limit", "100")
		w.Header().Set("x-ratelimit-remaining", "99")
		w.Header().Set("x-ratelimit-reset", "1700000000")
		w.Header().Set("retry-after", "5")
		_, _ = w.Write(docsend2PDFTestBytes)
	}, upload)

	token := &models.RuntimeToken{}
	out, err := docsend2PDFExecute(executor, map[string]any{
		"url":      " https://docsend.com/view/abc123 ",
		"email":    "user@example.com",
		"passcode": "secret",
	}, token)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	if method != http.MethodPost || path != "/api/convert" {
		t.Fatalf("request = %s %s", method, path)
	}
	if accept != "application/pdf, application/json" || contentType != "application/json" || userAgent != providers.ProviderUserAgent {
		t.Fatalf("headers = accept %q, content-type %q, user-agent %q", accept, contentType, userAgent)
	}
	if body["url"] != "https://docsend.com/view/abc123" || body["email"] != "user@example.com" || body["passcode"] != "secret" {
		t.Fatalf("body = %#v", body)
	}
	if _, present := body["returnPdfBase64"]; present {
		t.Fatalf("body leaked local-only option: %#v", body)
	}

	if upload.token != token || upload.filename != "quarterly-report.pdf" || upload.mimeType != "application/pdf" {
		t.Fatalf("upload = %#v", upload)
	}
	if !bytes.Equal(upload.body, docsend2PDFTestBytes) {
		t.Fatalf("uploaded body = %q", upload.body)
	}

	payload := out.(map[string]any)
	if payload["succeeded"] != true || payload["contentType"] != "application/pdf" || payload["contentLength"] != len(docsend2PDFTestBytes) {
		t.Fatalf("payload = %#v", payload)
	}
	rateLimit := payload["rateLimit"].(map[string]any)
	if rateLimit["limit"] != int64(100) || rateLimit["remaining"] != int64(99) || rateLimit["reset"] != int64(1700000000) || rateLimit["retryAfter"] != int64(5) {
		t.Fatalf("rateLimit = %#v", rateLimit)
	}
	pdf := payload["pdf"].(map[string]any)
	if pdf["name"] != "quarterly-report.pdf" || pdf["mimetype"] != "application/pdf" || pdf["downloadUrl"] != "/v1/files/11" {
		t.Fatalf("pdf = %#v", pdf)
	}
	if _, present := pdf["base64"]; present {
		t.Fatalf("pdf leaked base64: %#v", pdf)
	}
}

func TestDocsend2PDFConvertReturnsBase64(t *testing.T) {
	t.Parallel()

	executor := NewDocsend2PDFTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/pdf")
		w.Header().Set("content-disposition", `attachment; filename="ignored.pdf"`)
		_, _ = w.Write(docsend2PDFTestBytes)
	}, nil)

	out, err := docsend2PDFExecute(executor, map[string]any{
		"url":             "https://docsend.com/view/abc123",
		"outputName":      "Q4 Report",
		"returnPdfBase64": true,
	}, nil)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	payload := out.(map[string]any)
	if payload["contentLength"] != len(docsend2PDFTestBytes) {
		t.Fatalf("contentLength = %#v", payload["contentLength"])
	}
	rateLimit := payload["rateLimit"].(map[string]any)
	if len(rateLimit) != 0 {
		t.Fatalf("rateLimit = %#v, want empty when headers are absent", rateLimit)
	}
	pdf := payload["pdf"].(map[string]any)
	if pdf["name"] != "Q4 Report.pdf" || pdf["mimetype"] != "application/pdf" {
		t.Fatalf("pdf = %#v", pdf)
	}
	if _, present := pdf["downloadUrl"]; present {
		t.Fatalf("pdf leaked downloadUrl: %#v", pdf)
	}
	decoded, err := base64.StdEncoding.DecodeString(pdf["base64"].(string))
	if err != nil || !bytes.Equal(decoded, docsend2PDFTestBytes) {
		t.Fatalf("base64 = %q (decoded %q, err %v)", pdf["base64"], decoded, err)
	}
}

func TestDocsend2PDFInputValidation(t *testing.T) {
	t.Parallel()

	executor := NewDocsend2PDFTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}, &docsend2PDFUpload{})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing url", map[string]any{}},
		{"empty url", map[string]any{"url": "  "}},
		{"non-string url", map[string]any{"url": 42}},
		{"not absolute", map[string]any{"url": "docsend.com/view/abc"}},
		{"http url", map[string]any{"url": "http://docsend.com/view/abc"}},
		{"credentials", map[string]any{"url": "https://user:pass@docsend.com/view/abc"}},
		{"foreign host", map[string]any{"url": "https://example.com/view/abc"}},
		{"host suffix trick", map[string]any{"url": "https://docsend.com.evil.example/view/abc"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := docsend2PDFExecute(executor, test.input, &models.RuntimeToken{})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "docsend_2_pdf.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestDocsend2PDFProviderErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"bad request", http.StatusBadRequest, `{"message":"bad docsend url"}`, "provider_error", http.StatusBadRequest},
		{"unauthorized", http.StatusUnauthorized, `{"error":"blocked"}`, "provider_error", http.StatusBadGateway},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := NewDocsend2PDFTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}, &docsend2PDFUpload{})

			_, err := docsend2PDFExecute(executor, map[string]any{"url": "https://docsend.com/view/abc"}, &models.RuntimeToken{})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)

			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && runtimeError.Message == "" {
				t.Fatalf("error %v has no upstream message", err)
			}
		})
	}
}

func TestDocsend2PDFRejectsUnexpectedResponses(t *testing.T) {
	t.Parallel()

	for name, handler := range map[string]http.HandlerFunc{
		"non pdf content type": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("content-type", "application/json")
			_, _ = io.WriteString(w, `{"ok":true}`)
		},
		"empty pdf": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("content-type", "application/pdf")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := NewDocsend2PDFTestExecutor(t, handler, &docsend2PDFUpload{})
			_, err := docsend2PDFExecute(executor, map[string]any{"url": "https://docsend.com/view/abc"}, &models.RuntimeToken{})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestDocsend2PDFOversizedOutput(t *testing.T) {
	t.Parallel()

	executor := NewDocsend2PDFTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/pdf")
		_, _ = w.Write(docsend2PDFTestBytes)
	}, &docsend2PDFUpload{})
	executor.maxBytes = len(docsend2PDFTestBytes) - 1

	_, err := docsend2PDFExecute(executor, map[string]any{"url": "https://docsend.com/view/abc"}, &models.RuntimeToken{})
	providertest.RequireRuntimeStatus(t, err, "file_too_large", http.StatusRequestEntityTooLarge)
}

func TestDocsend2PDFMissingTransitStorage(t *testing.T) {
	t.Parallel()

	executor := NewDocsend2PDFTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call without transit storage")
	}, nil)

	_, err := docsend2PDFExecute(executor, map[string]any{"url": "https://docsend.com/view/abc"}, nil)
	providertest.RequireRuntimeStatus(t, err, "policy_denied", http.StatusForbidden)
}
