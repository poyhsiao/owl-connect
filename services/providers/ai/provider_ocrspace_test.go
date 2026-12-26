package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const ocrspaceTestCredentials = `{"apiKey":"ocr-secret"}`

func newOcrspaceTestExecutor(t *testing.T, handler http.HandlerFunc) *ocrspaceExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	var reader providers.TransitReader = func(_ context.Context, _ *models.RuntimeToken, _ int64) (*models.FileRecord, []byte, error) {
		return &models.FileRecord{}, []byte("fake-image"), nil
	}
	executor := NewOcrspaceExecutor(reader)
	executor.baseURL, executor.statsBaseURL = server.URL, server.URL
	return executor
}

func TestOcrspaceActions(t *testing.T) {
	t.Parallel()

	executor := newOcrspaceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "ocr-secret" {
			t.Errorf("apikey = %q", r.Header.Get("apikey"))
		}
		if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("content-type"), "multipart/form-data") {
			t.Errorf("request = %s %s", r.Method, r.Header.Get("content-type"))
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Fatalf("multipart reader: %v", err)
		}
		form := map[string]string{}
		for {
			part, err := reader.NextPart()
			if err != nil {
				break
			}
			content, _ := io.ReadAll(part)
			form[part.FormName()] = string(content)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/parse/image":
			if form["url"] != "https://93.184.216.34/a.png" || form["language"] != "eng" {
				t.Errorf("parse form = %#v", form)
			}
			_, _ = w.Write([]byte(`{"OCRExitCode":1,"IsErroredOnProcessing":false,"ParsedResults":[{"FileParseExitCode":1,"ParsedText":"hello"}]}`))
		case "/conversions":
			if form["startDate"] != "lastMonth" {
				t.Errorf("stats form = %#v", form)
			}
			_, _ = w.Write([]byte(`{"Engine1":2,"Engine2":3,"Total":5}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ocrspace.extract_text",
		Credentials: ocrspaceTestCredentials,
		Input:       map[string]any{"url": "https://93.184.216.34/a.png", "language": "eng"},
	})
	if err != nil {
		t.Fatalf("extract_text: %v", err)
	}
	if result.(map[string]any)["text"] != "hello" {
		t.Fatalf("result = %#v", result)
	}

	stats, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ocrspace.get_conversion_stats",
		Credentials: ocrspaceTestCredentials,
		Input:       map[string]any{"startDate": "lastMonth"},
	})
	if err != nil {
		t.Fatalf("get_conversion_stats: %v", err)
	}
	if stats.(map[string]any)["total"] != 5 || stats.(map[string]any)["period"] != "lastMonth" {
		t.Fatalf("stats = %#v", stats)
	}
}

func TestOcrspaceValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOcrspaceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ErrorMessage":"ocr-secret denied"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"ocrspace.extract_text", nil},
		{"ocrspace.extract_text", map[string]any{"url": "http://127.0.0.1/a.png"}},
		{"ocrspace.extract_text", map[string]any{"url": "https://93.184.216.34/a.png", "ocrEngine": "9"}},
		{"ocrspace.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: ocrspaceTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "ocrspace.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ocrspace.extract_text",
		Credentials: `{}`,
		Input:       map[string]any{"url": "https://93.184.216.34/a.png"},
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ocrspace.extract_text",
		Credentials: ocrspaceTestCredentials,
		Input:       map[string]any{"url": "https://93.184.216.34/a.png"},
	})
	if err == nil || strings.Contains(err.Error(), "ocr-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
