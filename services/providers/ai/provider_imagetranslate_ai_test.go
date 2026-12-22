package ai

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"app/models"
)

const imagetranslateTestCredentials = `{"apiKey":"sk_imagetranslate_test"}`

var imagetranslateTestSource = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}
var imagetranslateTestResult = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x02, 0x03, 0x04}

type imagetranslateUpload struct {
	token    *models.RuntimeToken
	filename string
	body     []byte
	mimeType string
}

func NewImageTranslateTestExecutor(t *testing.T, handler http.HandlerFunc, upload *imagetranslateUpload) *imagetranslateExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewImageTranslateExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.allowPrivateNetwork = true
	if upload != nil {
		executor.upload = func(_ context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			upload.token, upload.filename, upload.body, upload.mimeType = token, filename, body, mimeType
			return &models.FileRecord{ID: 21, Filename: filename, Size: int64(len(body))}, nil
		}
	}

	return executor
}

func imagetranslateExecute(executor *imagetranslateExecutor, input map[string]any, token *models.RuntimeToken) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "imagetranslate_ai.translate_image",
		Input:       input,
		Credentials: imagetranslateTestCredentials,
		Token:       token,
	})
}

func imagetranslateSuccessHandler(t *testing.T, capture *map[string]any, upload *imagetranslateUpload) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/source.png":
			if accept := r.Header.Get("accept"); accept != "image/jpeg, image/png, image/webp" {
				t.Errorf("source accept = %q", accept)
			}
			w.Header().Set("content-type", "image/png")
			_, _ = w.Write(imagetranslateTestSource)
		case "/translate/image":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			if auth := r.Header.Get("authorization"); auth != "Bearer sk_imagetranslate_test" {
				t.Errorf("authorization = %q", auth)
			}
			if key := r.Header.Get("idempotency-key"); key != "3f0c1a52-1f8f-4f3d-9a3a-2f6c5d7e8b90" {
				t.Errorf("idempotency-key = %q", key)
			}
			if accept := r.Header.Get("accept"); accept != "application/json" {
				t.Errorf("accept = %q", accept)
			}
			if contentType := r.Header.Get("content-type"); contentType != "application/json" {
				t.Errorf("content-type = %q", contentType)
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			*capture = body
			result := "data:image/png;base64," + base64.StdEncoding.EncodeToString(imagetranslateTestResult)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resultImage":     result,
				"recordId":        "record-42",
				"remainingCredit": 17,
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func TestImageTranslateTranslateImageUploadsToTransit(t *testing.T) {
	t.Parallel()

	var body map[string]any
	upload := &imagetranslateUpload{}
	executor := NewImageTranslateTestExecutor(t, imagetranslateSuccessHandler(t, &body, upload), upload)
	token := &models.RuntimeToken{}
	sourceURL := executor.baseURL + "/source.png"

	out, err := imagetranslateExecute(executor, map[string]any{
		"imageUrl":       " " + sourceURL + " ",
		"targetLanguage": "zh-tw",
		"sourceLanguage": "en",
		"mode":           "manga",
		"translator":     "gemini",
		"customPrompt":   "keep honorifics",
		"idempotencyKey": "3f0c1a52-1f8f-4f3d-9a3a-2f6c5d7e8b90",
	}, token)
	if err != nil {
		t.Fatalf("translate_image: %v", err)
	}

	wantImage := "data:image/png;base64," + base64.StdEncoding.EncodeToString(imagetranslateTestSource)
	if body["imageBase64"] != wantImage {
		t.Fatalf("imageBase64 = %#v", body["imageBase64"])
	}
	for name, want := range map[string]string{
		"sourceLanguage": "en",
		"targetLanguage": "zh-tw",
		"mode":           "manga",
		"translator":     "gemini",
		"customPrompt":   "keep honorifics",
	} {
		if body[name] != want {
			t.Errorf("body %s = %#v, want %q", name, body[name], want)
		}
	}
	if _, present := body["idempotencyKey"]; present {
		t.Errorf("idempotencyKey leaked into the body: %#v", body)
	}

	if upload.token != token || upload.filename != "imagetranslate-result.png" || upload.mimeType != "image/png" {
		t.Fatalf("upload = %#v", upload)
	}
	if !bytes.Equal(upload.body, imagetranslateTestResult) {
		t.Fatalf("uploaded body = %v", upload.body)
	}

	payload := out.(map[string]any)
	if payload["recordId"] != "record-42" || payload["remainingCredit"] != int64(17) {
		t.Fatalf("payload = %#v", payload)
	}
	file := payload["file"].(map[string]any)
	if file["fileId"] != "21" || file["downloadUrl"] != "/v1/files/21" || file["mimeType"] != "image/png" || file["name"] != "imagetranslate-result.png" {
		t.Fatalf("file = %#v", file)
	}
}

func TestImageTranslateSourceValidation(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"source not found", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}},
		{"source not an image", func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "<html>not an image</html>")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := NewImageTranslateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/source" {
					test.handler(w, r)
					return
				}
				t.Errorf("unexpected upstream call %s", r.URL.Path)
			}, &imagetranslateUpload{})
			_, err := imagetranslateExecute(executor, map[string]any{
				"imageUrl":       executor.baseURL + "/source",
				"targetLanguage": "en",
				"idempotencyKey": "key",
			}, &models.RuntimeToken{})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}

	executor := NewImageTranslateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call %s", r.URL.Path)
	}, &imagetranslateUpload{})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "imagetranslate_ai.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestImageTranslateInputValidation(t *testing.T) {
	t.Parallel()

	executor := NewImageTranslateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call %s", r.URL.Path)
	}, &imagetranslateUpload{})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing imageUrl", map[string]any{"targetLanguage": "en", "idempotencyKey": "key"}},
		{"empty imageUrl", map[string]any{"imageUrl": "  ", "targetLanguage": "en", "idempotencyKey": "key"}},
		{"non-string imageUrl", map[string]any{"imageUrl": 42, "targetLanguage": "en", "idempotencyKey": "key"}},
		{"relative imageUrl", map[string]any{"imageUrl": "/image.png", "targetLanguage": "en", "idempotencyKey": "key"}},
		{"ftp imageUrl", map[string]any{"imageUrl": "ftp://example.com/image.png", "targetLanguage": "en", "idempotencyKey": "key"}},
		{"missing targetLanguage", map[string]any{"imageUrl": "https://example.com/image.png", "idempotencyKey": "key"}},
		{"auto targetLanguage", map[string]any{"imageUrl": "https://example.com/image.png", "targetLanguage": "AUTO", "idempotencyKey": "key"}},
		{"missing idempotencyKey", map[string]any{"imageUrl": "https://example.com/image.png", "targetLanguage": "en"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := imagetranslateExecute(executor, test.input, &models.RuntimeToken{})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestImageTranslateProviderErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"unsupported language"}`, "provider_error", http.StatusBadRequest},
		{"unauthorized", http.StatusUnauthorized, `{"error":"invalid key"}`, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := NewImageTranslateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/source.png":
					_, _ = w.Write(imagetranslateTestSource)
				case "/translate/image":
					w.WriteHeader(test.status)
					_, _ = io.WriteString(w, test.body)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			}, &imagetranslateUpload{})

			_, err := imagetranslateExecute(executor, map[string]any{
				"imageUrl":       executor.baseURL + "/source.png",
				"targetLanguage": "en",
				"idempotencyKey": "key",
			}, &models.RuntimeToken{})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && runtimeError.Message == "" {
				t.Fatalf("error %v has no upstream message", err)
			}
		})
	}
}

func TestImageTranslateRejectsUnexpectedResponses(t *testing.T) {
	t.Parallel()

	for name, response := range map[string]string{
		"malformed json":    `not json`,
		"missing result":    `{"recordId":"r","remainingCredit":1}`,
		"invalid data url":  `{"resultImage":"data:image/jpeg;base64,AAAA","recordId":"r","remainingCredit":1}`,
		"empty png":         `{"resultImage":"data:image/png;base64,","recordId":"r","remainingCredit":1}`,
		"missing record":    `{"resultImage":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(imagetranslateTestResult) + `","remainingCredit":1}`,
		"missing credit":    `{"resultImage":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(imagetranslateTestResult) + `","recordId":"r"}`,
		"negative credit":   `{"resultImage":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(imagetranslateTestResult) + `","recordId":"r","remainingCredit":-1}`,
		"fractional credit": `{"resultImage":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(imagetranslateTestResult) + `","recordId":"r","remainingCredit":1.5}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := NewImageTranslateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/source.png":
					_, _ = w.Write(imagetranslateTestSource)
				case "/translate/image":
					_, _ = io.WriteString(w, response)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			}, &imagetranslateUpload{})

			_, err := imagetranslateExecute(executor, map[string]any{
				"imageUrl":       executor.baseURL + "/source.png",
				"targetLanguage": "en",
				"idempotencyKey": "key",
			}, &models.RuntimeToken{})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestImageTranslateOversizedOutput(t *testing.T) {
	t.Parallel()

	var body map[string]any
	upload := &imagetranslateUpload{}
	executor := NewImageTranslateTestExecutor(t, imagetranslateSuccessHandler(t, &body, upload), upload)
	executor.maxBytes = len(imagetranslateTestResult) - 1

	_, err := imagetranslateExecute(executor, map[string]any{
		"imageUrl":       executor.baseURL + "/source.png",
		"targetLanguage": "en",
		"idempotencyKey": "3f0c1a52-1f8f-4f3d-9a3a-2f6c5d7e8b90",
	}, &models.RuntimeToken{})
	providertest.RequireRuntimeStatus(t, err, "file_too_large", http.StatusRequestEntityTooLarge)
}

func TestImageTranslateMissingTransitStorage(t *testing.T) {
	t.Parallel()

	executor := NewImageTranslateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call without transit storage")
	}, nil)

	_, err := imagetranslateExecute(executor, map[string]any{
		"imageUrl":       "https://example.com/image.png",
		"targetLanguage": "en",
		"idempotencyKey": "key",
	}, nil)
	providertest.RequireRuntimeStatus(t, err, "policy_denied", http.StatusForbidden)
}
