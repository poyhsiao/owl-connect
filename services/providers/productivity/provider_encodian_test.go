package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newEncodianTestExecutor(t *testing.T, handler http.HandlerFunc) *encodianExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEncodianExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEncodianActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	var paths []string
	executor := newEncodianTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("X-ApiKey")
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/api/v1/Core/GetPdfTextLayer" {
			_, _ = io.WriteString(w, `{"TextLayer":"hello","Filename":"a.txt"}`)
			return
		}
		_, _ = io.WriteString(w, `{"FileContent":"JVBERi0=","Filename":"out.pdf","OperationId":"op1","OperationStatus":"Success","Errors":[]}`)
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"encodian.compress_pdf", map[string]any{"fileContent": "JVBERi0=", "compressImages": true}},
		{"encodian.extract_pdf_pages", map[string]any{"fileContent": "JVBERi0=", "startPage": 1, "endPage": 2}},
		{"encodian.get_pdf_text_layer", map[string]any{"fileName": "a.pdf", "fileContent": "JVBERi0="}},
		{"encodian.secure_pdf_document", map[string]any{"fileName": "a.pdf", "fileContent": "JVBERi0=", "userPassword": "pw"}},
		{"encodian.unlock_pdf_document", map[string]any{"fileName": "a.pdf", "fileContent": "JVBERi0=", "password": "pw"}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if apiKey != "s3cr3t-key" || len(paths) != 5 || paths[0] != "/api/v1/Core/CompressPdf" {
		t.Fatalf("apiKey=%q paths=%v", apiKey, paths)
	}
}

func TestEncodianValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEncodianTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"HttpStatusMessage":"s3cr3t-key rejected"}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"encodian.compress_pdf", nil},
		{"encodian.extract_pdf_pages", map[string]any{"fileContent": "x", "pageNumbers": "1", "startPage": 1}},
		{"encodian.extract_pdf_pages", map[string]any{"fileContent": "x"}},
		{"encodian.secure_pdf_document", map[string]any{"fileName": "a", "fileContent": "x"}},
		{"encodian.unlock_pdf_document", map[string]any{"fileName": "a", "fileContent": "x"}},
		{"encodian.unknown", nil},
	} {
		expect := "invalid_input"
		if tc.action == "encodian.unknown" {
			expect = "action_not_found"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, expect)
	}
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`, `{"apiKey":"k","apiBaseUrl":"https://evil.example.com"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "encodian.compress_pdf", Credentials: invalid, Input: map[string]any{"fileContent": "x"},
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "encodian.compress_pdf", Credentials: credentials, Input: map[string]any{"fileContent": "x"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEncodianProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewEncodianProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodPost, Path: "/api/v1/Utility/CreateGuid",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
