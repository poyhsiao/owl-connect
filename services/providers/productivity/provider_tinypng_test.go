package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tinypngTestCredentials = `{"apiKey":"tinypng-secret"}`

func newTinyPNGTestExecutor(t *testing.T, handler http.HandlerFunc) *tinypngExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTinyPNGExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTinyPNGActions(t *testing.T) {
	t.Parallel()

	shrinkExecutor := newTinyPNGTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/shrink" {
			t.Errorf("request = %s %s, want POST /shrink", r.Method, r.URL.Path)
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "api" || pass != "tinypng-secret" {
			t.Errorf("basic auth = %q:%q ok=%v", user, pass, ok)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Location", "https://api.tinify.com/output/image-1")
		w.Header().Set("Compression-Count", "3")
		_, _ = w.Write([]byte(`{"input":{"size":100},"output":{"size":50}}`))
	})
	out, err := shrinkExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tinypng.shrink_image", Credentials: tinypngTestCredentials,
		Input: map[string]any{"sourceUrl": "https://example.com/pic.png"},
	})
	if err != nil {
		t.Fatalf("shrink_image: %v", err)
	}
	if record := out.(map[string]any); record["imageId"] != "image-1" || record["compressionCount"] != 3 {
		t.Fatalf("shrink output = %v", record)
	}

	binaryExecutor := newTinyPNGTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/shrink" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "application/octet-stream" {
			t.Errorf("content-type = %q", got)
		}
		w.Header().Set("Location", "https://api.tinify.com/output/image-2")
		_, _ = w.Write([]byte(`{"input":{},"output":{"url":"https://api.tinify.com/output/image-2"}}`))
	})
	out, err = binaryExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tinypng.shrink_image", Credentials: tinypngTestCredentials,
		Input: map[string]any{"contentBase64": base64.StdEncoding.EncodeToString([]byte("png-bytes"))},
	})
	if err != nil {
		t.Fatalf("shrink base64: %v", err)
	}
	if record := out.(map[string]any); record["imageId"] != "image-2" {
		t.Fatalf("shrink output = %v", record)
	}

	outputExecutor := newTinyPNGTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/output/image-1" {
			t.Errorf("request = %s %s, want GET /output/image-1", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("compressed"))
	})
	out, err = outputExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "tinypng.output_image", Credentials: tinypngTestCredentials,
		Input: map[string]any{"imageId": "image-1"},
	})
	if err != nil {
		t.Fatalf("output_image: %v", err)
	}
	if record := out.(map[string]any); record["contentBase64"] == "" || record["contentType"] != "image/png" {
		t.Fatalf("output = %v", record)
	}
}

func TestTinyPNGValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTinyPNGTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tinypng-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinypng.shrink_image", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinypng.shrink_image", Credentials: tinypngTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinypng.output_image", Credentials: tinypngTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinypng.shrink_image", Credentials: tinypngTestCredentials, Input: map[string]any{"sourceUrl": "https://example.com/a.png"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tinypng-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinypng.unknown", Credentials: tinypngTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
