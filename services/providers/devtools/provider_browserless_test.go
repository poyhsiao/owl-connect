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

const browserlessTestCredentials = `{"apiKey":"test-key"}`

type browserlessUpload struct {
	filename string
	body     []byte
	mimeType string
}

func newBrowserlessTestExecutor(t *testing.T, handler http.HandlerFunc, upload *browserlessUpload) *browserlessExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBrowserlessExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL
	if upload != nil {
		executor.upload = func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			upload.filename, upload.body, upload.mimeType = filename, body, mimeType
			return &models.FileRecord{ID: 7, Filename: filename, Size: int64(len(body))}, nil
		}
	}

	return executor
}

func TestBrowserlessFetchContent(t *testing.T) {
	t.Parallel()

	executor := newBrowserlessTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/content" || r.URL.Query().Get("token") != "test-key" {
			t.Errorf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		if r.Header.Get("accept") != "text/html" || r.Header.Get("content-type") != "application/json" {
			t.Errorf("headers = %v", r.Header)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["url"] != "https://example.com" || body["waitForTimeout"] != float64(100) {
			t.Errorf("body = %#v", body)
		}
		if _, ok := body["rejectResourceTypes"]; !ok {
			t.Errorf("body = %#v", body)
		}
		_, _ = io.WriteString(w, "<html>ok</html>")
	}, nil)

	out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "browserless.fetch_content",
		Input: map[string]any{
			"url":                 "https://example.com",
			"waitForTimeout":      float64(100),
			"rejectResourceTypes": []any{"image", "media"},
		},
		Credentials: browserlessTestCredentials,
	})
	if err != nil {
		t.Fatalf("fetch_content: %v", err)
	}
	if out.(map[string]any)["html"] != "<html>ok</html>" {
		t.Fatalf("html = %#v", out)
	}
}

func TestBrowserlessBinaryActions(t *testing.T) {
	t.Parallel()

	for action, path := range map[string]string{
		"browserless.take_screenshot": "/screenshot",
		"browserless.generate_pdf":    "/pdf",
	} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			contentType := "image/png"
			expectedName := "browserless-screenshot.png"
			if action == "browserless.generate_pdf" {
				contentType = "application/pdf"
				expectedName = "browserless-document.pdf"
			}
			upload := &browserlessUpload{}
			executor := newBrowserlessTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != path {
					t.Errorf("path = %s", r.URL.Path)
				}
				w.Header().Set("content-type", contentType+"; charset=binary")
				_, _ = w.Write([]byte("artifact-bytes"))
			}, upload)

			out, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
				ActionID:    action,
				Input:       map[string]any{"html": "<h1>hi</h1>"},
				Credentials: browserlessTestCredentials,
				Token:       &models.RuntimeToken{},
			})
			if err != nil {
				t.Fatalf("%s: %v", action, err)
			}
			if upload.filename != expectedName || upload.mimeType != contentType || !bytes.Equal(upload.body, []byte("artifact-bytes")) {
				t.Fatalf("upload = %#v", upload)
			}
			file := out.(map[string]any)["file"].(map[string]any)
			if file["fileId"] != "7" || file["downloadUrl"] != "/v1/files/7" || file["mimeType"] != contentType {
				t.Fatalf("file = %#v", file)
			}
		})
	}
}

func TestBrowserlessRejectsPrivateURL(t *testing.T) {
	t.Parallel()

	var reachedUpstream bool
	executor := newBrowserlessTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		reachedUpstream = true
		_, _ = io.WriteString(w, "<html>ok</html>")
	}, nil)

	for _, target := range []string{
		"http://127.0.0.1/internal",
		"http://169.254.169.254/latest/meta-data",
		"http://[::1]/internal",
		"https://user:pass@example.com",
		"ftp://example.com/file",
		"/relative/path",
	} {
		_, err := executor.Execute(devtoolsBlockPrivateContext(), contract.ExecuteRequest{
			ActionID:    "browserless.fetch_content",
			Input:       map[string]any{"url": target},
			Credentials: browserlessTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	if reachedUpstream {
		t.Fatal("invalid target URL reached Browserless")
	}
}

func TestBrowserlessErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBrowserlessTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}, &browserlessUpload{})

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "browserless.fetch_content", Input: map[string]any{"url": "https://example.com"}, Credentials: browserlessTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad token"}`
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "browserless.fetch_content", Input: map[string]any{"url": "https://example.com"}, Credentials: browserlessTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusBadRequest, `{"message":"bad request"}`
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "browserless.fetch_content", Input: map[string]any{"url": "https://example.com"}, Credentials: browserlessTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "browserless.fetch_content", Credentials: browserlessTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "browserless.fetch_content", Input: map[string]any{"url": "https://example.com", "html": "<p>x</p>"}, Credentials: browserlessTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "browserless.fetch_content", Input: map[string]any{"url": "https://example.com"}})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "browserless.unknown", Credentials: browserlessTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBrowserlessRequiresTransitStorage(t *testing.T) {
	t.Parallel()

	executor := newBrowserlessTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "image/png")
		_, _ = w.Write([]byte("png"))
	}, nil)

	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "browserless.take_screenshot",
		Input:       map[string]any{"url": "https://example.com"},
		Credentials: browserlessTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "policy_denied")
}
