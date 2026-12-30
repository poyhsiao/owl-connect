package productivity

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const docsend2PdfTestURL = "https://docsend.com/view/abc123"

var docsend2PdfTestPDF = []byte("%PDF-1.7 test document")

type docsend2PdfUpload struct {
	token    *models.RuntimeToken
	filename string
	body     []byte
	mimeType string
}

func newDocsend2PdfTestExecutor(t *testing.T, handler http.HandlerFunc, upload *docsend2PdfUpload) *docsend2PdfExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDocsend2PdfExecutor(nil)
	executor.client, executor.convertURL = server.Client(), server.URL
	if upload != nil {
		executor.upload = func(_ context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			upload.token, upload.filename, upload.body, upload.mimeType = token, filename, body, mimeType
			return &models.FileRecord{ID: 7, Filename: filename, Size: int64(len(body))}, nil
		}
	}

	return executor
}

func TestDocsend2PdfConvertInlineBase64(t *testing.T) {
	t.Parallel()

	var gotMethod, gotAccept, gotContentType string
	var gotBody map[string]any
	executor := newDocsend2PdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotAccept, gotContentType = r.Method, r.Header.Get("accept"), r.Header.Get("content-type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("content-type", "application/pdf")
		w.Header().Set("content-disposition", `attachment; filename="quarterly report"`)
		w.Header().Set("content-length", strconv.Itoa(len(docsend2PdfTestPDF)))
		w.Header().Set("x-ratelimit-limit", "10")
		w.Header().Set("x-ratelimit-remaining", "9")
		w.Header().Set("retry-after", "2")
		_, _ = w.Write(docsend2PdfTestPDF)
	}, nil)

	token := &models.RuntimeToken{}
	out, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "docsend_2_pdf.convert",
		Input: map[string]any{
			"url":             " " + docsend2PdfTestURL + " ",
			"email":           "reader@example.com",
			"passcode":        "open-sesame",
			"returnPdfBase64": true,
		},
		Token: token,
	})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if gotMethod != http.MethodPost || gotAccept != "application/pdf, application/json" || gotContentType != "application/json" {
		t.Fatalf("request = %s accept %q content-type %q", gotMethod, gotAccept, gotContentType)
	}
	if gotBody["url"] != docsend2PdfTestURL || gotBody["email"] != "reader@example.com" || gotBody["passcode"] != "open-sesame" {
		t.Fatalf("body = %#v", gotBody)
	}
	payload := out.(map[string]any)
	if payload["succeeded"] != true || payload["contentType"] != "application/pdf" || payload["contentLength"] != int64(len(docsend2PdfTestPDF)) {
		t.Fatalf("payload = %#v", payload)
	}
	rateLimit := payload["rateLimit"].(map[string]any)
	if rateLimit["limit"] != int64(10) || rateLimit["remaining"] != int64(9) || rateLimit["retryAfter"] != int64(2) {
		t.Fatalf("rateLimit = %#v", rateLimit)
	}
	pdf := payload["pdf"].(map[string]any)
	if pdf["name"] != "quarterly report.pdf" || pdf["mimetype"] != "application/pdf" {
		t.Fatalf("pdf = %#v", pdf)
	}
	decoded, err := base64.StdEncoding.DecodeString(pdf["base64"].(string))
	if err != nil || !bytes.Equal(decoded, docsend2PdfTestPDF) {
		t.Fatalf("base64 = %q (%v)", pdf["base64"], err)
	}
}

func TestDocsend2PdfConvertUploadsTransit(t *testing.T) {
	t.Parallel()

	upload := &docsend2PdfUpload{}
	executor := newDocsend2PdfTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "application/pdf")
		w.Header().Set("content-disposition", `attachment; filename="ignored.pdf"`)
		_, _ = w.Write(docsend2PdfTestPDF)
	}, upload)

	token := &models.RuntimeToken{}
	out, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "docsend_2_pdf.convert",
		Input:    map[string]any{"url": docsend2PdfTestURL, "outputName": "custom"},
		Token:    token,
	})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if upload.token != token || upload.filename != "custom.pdf" || upload.mimeType != "application/pdf" {
		t.Fatalf("upload = %#v", upload)
	}
	if !bytes.Equal(upload.body, docsend2PdfTestPDF) {
		t.Fatalf("uploaded body = %v", upload.body)
	}
	pdf := out.(map[string]any)["pdf"].(map[string]any)
	if pdf["downloadUrl"] != "/v1/files/7" {
		t.Fatalf("pdf = %#v", pdf)
	}
	if _, ok := pdf["base64"]; ok {
		t.Fatalf("pdf = %#v, want no base64", pdf)
	}
}

func TestDocsend2PdfMissingTransit(t *testing.T) {
	t.Parallel()

	executor := newDocsend2PdfTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Errorf("unexpected request")
	}, nil)

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "docsend_2_pdf.convert",
		Input:    map[string]any{"url": docsend2PdfTestURL},
	})
	providertest.RequireRuntimeStatus(t, err, "policy_denied", http.StatusForbidden)
}

func TestDocsend2PdfInputErrors(t *testing.T) {
	t.Parallel()

	executor := newDocsend2PdfTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Errorf("unexpected request")
	}, nil)

	for _, test := range []struct {
		name string
		url  any
	}{
		{"missing", nil},
		{"not a url", "not a url"},
		{"http", "http://docsend.com/view/abc"},
		{"other host", "https://example.com/view/abc"},
		{"credentials", "https://user:pass@docsend.com/view/abc"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
				ActionID: "docsend_2_pdf.convert",
				Input:    map[string]any{"url": test.url, "returnPdfBase64": true},
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestDocsend2PdfUnexpectedContentType(t *testing.T) {
	t.Parallel()

	executor := newDocsend2PdfTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"error":"no pdf"}`)
	}, nil)

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "docsend_2_pdf.convert",
		Input:    map[string]any{"url": docsend2PdfTestURL, "returnPdfBase64": true},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestDocsend2PdfUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"bad request", http.StatusBadRequest, `{"message":"bad url"}`, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newDocsend2PdfTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}, nil)
			_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
				ActionID: "docsend_2_pdf.convert",
				Input:    map[string]any{"url": docsend2PdfTestURL, "returnPdfBase64": true},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestDocsend2PdfUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewDocsend2PdfExecutor(nil)
	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{ActionID: "docsend_2_pdf.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
