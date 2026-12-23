package productivity

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const algoDocsTestCredentials = `{"apiKey":"secret"}`

func algoDocsTestExecutor(t *testing.T, handler http.HandlerFunc) *algoDocsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &algoDocsExecutor{client: server.Client(), baseURL: server.URL}
}

func algoDocsExecute(executor *algoDocsExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAlgoDocsRequests(t *testing.T) {
	t.Parallel()
	var method, path, query, apiKey, uploadedURL string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, apiKey = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("x-api-key")
		uploadedURL = ""
		switch r.URL.Path {
		case "/me":
			_, _ = io.WriteString(w, `{"fullName":"Ada Lovelace","email":"ada@example.com","plan":"pro"}`)
		case "/extractors":
			_, _ = io.WriteString(w, `[{"id":"e1","name":"Invoice"}]`)
		case "/folders":
			_, _ = io.WriteString(w, `[{"id":"f1","name":"Root"}]`)
		case "/document/upload_url/e1/f1":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart: %v", err)
			}
			uploadedURL = r.FormValue("url")
			_, _ = io.WriteString(w, `{"id":12,"fileSize":3,"fileMD5CheckSum":"abc","uploadedAt":"2026-01-01"}`)
		case "/extracted_data/9":
			_, _ = io.WriteString(w, `[{"id":"r1","documentId":9}]`)
		case "/extracted_data/e1":
			_, _ = io.WriteString(w, `[{"id":"r2","documentId":9}]`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	executor := &algoDocsExecutor{client: server.Client(), baseURL: server.URL}

	out, err := algoDocsExecute(executor, "algo_docs.get_me", map[string]any{}, algoDocsTestCredentials)
	if err != nil {
		t.Fatalf("get me: %v", err)
	}
	identity := out.(map[string]any)
	if method != http.MethodGet || path != "/me" || apiKey != "secret" {
		t.Fatalf("request = %s %s key=%s", method, path, apiKey)
	}
	if identity["fullName"] != "Ada Lovelace" || identity["email"] != "ada@example.com" || identity["raw"].(map[string]any)["plan"] != "pro" {
		t.Fatalf("identity = %#v", identity)
	}

	out, err = algoDocsExecute(executor, "algo_docs.list_extractors", map[string]any{}, algoDocsTestCredentials)
	if err != nil {
		t.Fatalf("list extractors: %v", err)
	}
	if len(out.(map[string]any)["extractors"].([]any)) != 1 || out.(map[string]any)["raw"] == nil {
		t.Fatalf("extractors = %#v", out)
	}

	if _, err := algoDocsExecute(executor, "algo_docs.list_folders", map[string]any{}, algoDocsTestCredentials); err != nil {
		t.Fatalf("list folders: %v", err)
	}
	if path != "/folders" {
		t.Fatalf("path = %s", path)
	}

	out, err = algoDocsExecute(executor, "algo_docs.upload_document_from_url", map[string]any{
		"extractorId": "e1",
		"folderId":    "f1",
		"fileUrl":     "https://example.com/invoice.pdf",
	}, algoDocsTestCredentials)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if method != http.MethodPost || path != "/document/upload_url/e1/f1" || uploadedURL != "https://example.com/invoice.pdf" {
		t.Fatalf("request = %s %s url=%q", method, path, uploadedURL)
	}
	if out.(map[string]any)["document"].(map[string]any)["id"] != float64(12) {
		t.Fatalf("out = %#v", out)
	}

	if _, err := algoDocsExecute(executor, "algo_docs.get_extracted_data_by_document", map[string]any{"documentId": 9}, algoDocsTestCredentials); err != nil {
		t.Fatalf("extracted by document: %v", err)
	}
	if path != "/extracted_data/9" {
		t.Fatalf("path = %s", path)
	}

	if _, err := algoDocsExecute(executor, "algo_docs.list_extracted_data", map[string]any{
		"extractorId": "e1",
		"folderId":    "f1",
		"limit":       25,
		"date":        "2026-01-02T03:04:05",
	}, algoDocsTestCredentials); err != nil {
		t.Fatalf("list extracted data: %v", err)
	}
	if path != "/extracted_data/e1" || query != "date=2026-01-02T03%3A04%3A05&folder_id=f1&limit=25" {
		t.Fatalf("request = %s ?%s", path, query)
	}
}

func TestAlgoDocsInvalidInput(t *testing.T) {
	t.Parallel()
	executor := algoDocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"algo_docs.upload_document_from_url", map[string]any{"extractorId": "e", "folderId": "f"}},
		{"algo_docs.upload_document_from_url", map[string]any{"folderId": "f", "fileUrl": "https://example.com"}},
		{"algo_docs.get_extracted_data_by_document", map[string]any{}},
		{"algo_docs.get_extracted_data_by_document", map[string]any{"documentId": 0}},
		{"algo_docs.list_extracted_data", map[string]any{}},
		{"algo_docs.list_extracted_data", map[string]any{"extractorId": "e", "limit": 1.5}},
	} {
		_, err := algoDocsExecute(executor, test.action, test.input, algoDocsTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := algoDocsExecute(executor, "algo_docs.unknown", nil, algoDocsTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAlgoDocsUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"algodocs says no"}`)
	})
	executor := &algoDocsExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "provider_error"},
		{http.StatusNotFound, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := algoDocsExecute(executor, "algo_docs.get_me", map[string]any{}, algoDocsTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAlgoDocsCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := algoDocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := algoDocsExecute(executor, "algo_docs.get_me", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAlgoDocsInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		action   string
		response string
	}{
		"identity array":    {"algo_docs.get_me", `[]`},
		"extractors object": {"algo_docs.list_extractors", `{"id":"e"}`},
		"extractor item":    {"algo_docs.list_extractors", `[1]`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := algoDocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.response)
			})
			_, err := algoDocsExecute(executor, test.action, map[string]any{}, algoDocsTestCredentials)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}
