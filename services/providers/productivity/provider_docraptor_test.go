package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const docRaptorTestCredentials = `{"apiKey":"secret"}`

func newDocRaptorTestExecutor(t *testing.T, handler http.HandlerFunc) *DocRaptorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DocRaptorExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDocRaptorCreateHostedDocument(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newDocRaptorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/docs" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		for name, want := range map[string]string{
			"Accept":       "application/json",
			"Content-Type": "application/json",
			"User-Agent":   providers.ProviderUserAgent,
		} {
			if got := r.Header.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)

		_, _ = io.WriteString(w, `{"document_url":"https://docraptor.test/a.pdf","id":"doc_1","number_of_pages":3}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "docraptor.create_hosted_document",
		Credentials: docRaptorTestCredentials,
		Input: map[string]any{
			"name":                "report",
			"documentType":        "pdf",
			"documentContent":     "<html><body>hi</body></html>",
			"test":                true,
			"referrer":            "https://example.com/page",
			"hostedDownloadLimit": 5,
			"princeOptions":       map[string]any{"no_compression": true},
		},
	})
	if err != nil {
		t.Fatalf("create_hosted_document: %v", err)
	}

	doc, _ := request["doc"].(map[string]any)
	for key, want := range map[string]any{
		"hosted":                true,
		"name":                  "report",
		"type":                  "pdf",
		"document_content":      "<html><body>hi</body></html>",
		"test":                  true,
		"referrer":              "https://example.com/page",
		"hosted_download_limit": float64(5),
	} {
		if doc[key] != want {
			t.Errorf("doc[%s] = %#v, want %#v", key, doc[key], want)
		}
	}
	if options, ok := doc["prince_options"].(map[string]any); !ok || options["no_compression"] != true {
		t.Errorf("prince_options = %#v", doc["prince_options"])
	}

	record := out.(map[string]any)
	if record["documentUrl"] != "https://docraptor.test/a.pdf" || record["documentId"] != "doc_1" || record["numberOfPages"] != float64(3) {
		t.Fatalf("output = %#v", record)
	}
}

func TestDocRaptorInputValidation(t *testing.T) {
	t.Parallel()

	executor := newDocRaptorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling DocRaptor")
	})

	tests := []struct {
		name  string
		input map[string]any
	}{
		{"missing name", map[string]any{"documentType": "pdf", "documentContent": "<html/>"}},
		{"unsupported type", map[string]any{"name": "report", "documentType": "docx", "documentContent": "<html/>"}},
		{"missing source", map[string]any{"name": "report", "documentType": "pdf"}},
		{"both sources", map[string]any{"name": "report", "documentType": "pdf", "documentContent": "<html/>", "documentUrl": "https://example.com"}},
		{"insecure url", map[string]any{"name": "report", "documentType": "pdf", "documentUrl": "http://example.com"}},
		{"url credentials", map[string]any{"name": "report", "documentType": "pdf", "documentUrl": "https://user:pass@example.com"}},
		{"insecure referrer", map[string]any{"name": "report", "documentType": "pdf", "documentContent": "<html/>", "referrer": "http://example.com"}},
		{"non-positive download limit", map[string]any{"name": "report", "documentType": "pdf", "documentContent": "<html/>", "hostedDownloadLimit": 0}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "docraptor.create_hosted_document",
				Credentials: docRaptorTestCredentials,
				Input:       test.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestDocRaptorOutputNormalization(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		payload string
		wantURL string
	}{
		{"nested data", `{"data":{"download_url":"https://docraptor.test/data.pdf"}}`, "https://docraptor.test/data.pdf"},
		{"legacy DownloadUrl", `{"DownloadUrl":"https://docraptor.test/legacy.pdf"}`, "https://docraptor.test/legacy.pdf"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDocRaptorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.payload)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "docraptor.create_hosted_document",
				Credentials: docRaptorTestCredentials,
				Input:       map[string]any{"name": "report", "documentType": "pdf", "documentContent": "<html/>"},
			})
			if err != nil {
				t.Fatalf("create_hosted_document: %v", err)
			}
			if got := out.(map[string]any)["documentUrl"]; got != test.wantURL {
				t.Fatalf("documentUrl = %#v, want %q", got, test.wantURL)
			}
		})
	}

	executor := newDocRaptorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"unexpected":true}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "docraptor.create_hosted_document",
		Credentials: docRaptorTestCredentials,
		Input:       map[string]any{"name": "report", "documentType": "pdf", "documentContent": "<html/>"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestDocRaptorUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"server error", http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDocRaptorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"upstream failure"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "docraptor.create_hosted_document",
				Credentials: docRaptorTestCredentials,
				Input:       map[string]any{"name": "report", "documentType": "pdf", "documentContent": "<html/>"},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestDocRaptorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newDocRaptorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling DocRaptor")
	})
	for _, credentials := range []string{"", "   ", "not json", `{"baseUrl":"https://example.test"}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "docraptor.create_hosted_document",
			Credentials: credentials,
			Input:       map[string]any{"name": "report", "documentType": "pdf", "documentContent": "<html/>"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDocRaptorUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newDocRaptorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach DocRaptor")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "docraptor.create_document",
		Credentials: docRaptorTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
