package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

func TestKrakenIOExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, body string
	}
	var last recorded
	var serverURL string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodGet {
			last = recorded{r.Method, r.URL.Path, string(raw)}
		}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/user_status":
			_, _ = io.WriteString(w, `{"success":true,"active":true,"plan_name":"Plus","quota_total":1000,"quota_used":100,"quota_remaining":900}`)
		case r.URL.Path == "/v1/url":
			_, _ = io.WriteString(w, `{"success":true,"kraked_url":"`+serverURL+`/optimized.png","original_size":900,"kraked_size":300,"saved_bytes":600}`)
		case r.URL.Path == "/v1/upload":
			_, _ = io.WriteString(w, `{"success":true,"kraked_url":"`+serverURL+`/optimized.png","original_size":900,"kraked_size":300,"saved_bytes":600}`)
		case r.URL.Path == "/optimized.png":
			w.Header().Set("content-type", "image/png")
			_, _ = io.WriteString(w, "png-bytes")
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"success":false,"message":"missing"}`)
		}
	})
	serverURL = server.URL
	var uploadedName, uploadedMime string
	upload := func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		uploadedName, uploadedMime = filename, mimeType
		if string(body) != "png-bytes" {
			t.Errorf("upload body = %q", string(body))
		}
		return &models.FileRecord{ID: 7, Filename: filename}, nil
	}
	executor := NewKrakenIOExecutor(upload)
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"kr-key","apiSecret":"kr-secret"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kraken_io.get_user_status", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_user_status: %v", err)
	}
	if last.method != http.MethodPost || last.path != "/user_status" {
		t.Fatalf("request = %#v", last)
	}
	var statusBody map[string]any
	_ = json.Unmarshal([]byte(last.body), &statusBody)
	if auth, _ := statusBody["auth"].(map[string]any); auth["api_key"] != "kr-key" || auth["api_secret"] != "kr-secret" {
		t.Fatalf("auth = %#v", statusBody["auth"])
	}
	if out.(map[string]any)["planName"] != "Plus" {
		t.Fatalf("out = %#v", out)
	}

	last = recorded{}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kraken_io.optimize_image", Credentials: credentials,
		Input: map[string]any{"sourceUrl": "https://example.com/a.png", "lossy": true, "quality": float64(80)},
	})
	if err != nil {
		t.Fatalf("optimize_image: %v", err)
	}
	if last.path != "/v1/url" || uploadedName != "optimized.png" || uploadedMime != "image/png" {
		t.Fatalf("request = %#v, upload = %q/%q", last, uploadedName, uploadedMime)
	}
	if out.(map[string]any)["savedBytes"] != 600 {
		t.Fatalf("out = %#v", out)
	}

	last = recorded{}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kraken_io.optimize_image", Credentials: credentials,
		Input: map[string]any{"contentBase64": "aGVsbG8=", "fileName": "hello.png"},
	})
	if err != nil {
		t.Fatalf("optimize_image upload: %v", err)
	}
	if last.path != "/v1/upload" || !strings.Contains(last.body, "hello.png") {
		t.Fatalf("upload request = %#v", last)
	}

	for _, input := range []map[string]any{
		{},
		{"sourceUrl": "https://example.com/a.png", "quality": float64(101)},
		{"sourceUrl": "https://example.com/a.png", "resize": map[string]any{"strategy": "invalid"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "kraken_io.optimize_image", Credentials: credentials, Input: input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kraken_io.get_user_status"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kraken_io.get_user_status", Credentials: `{"apiKey":"kr-key"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kraken_io.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"success":false,"message":"bad kr-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kraken_io.get_user_status", Credentials: credentials,
	})
	if err == nil || strings.Contains(err.Error(), "kr-secret") {
		t.Fatalf("expected redacted error, got %v", err)
	}
	_ = providers.TransitUploader(upload)
}
