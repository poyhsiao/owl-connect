package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const imagetranslateAITestCredentials = `{"apiKey":"sk_imagetranslate_test"}`

var imagetranslateAITestPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}

type imagetranslateAIUpload struct {
	token    *models.RuntimeToken
	filename string
	body     []byte
	mimeType string
}

// newImageTranslateAITestExecutor points the executor at two test servers:
// one serving the source image URL and one standing in for the translation API.
func newImageTranslateAITestExecutor(t *testing.T, source, api http.HandlerFunc, upload *imagetranslateAIUpload) (*imageTranslateAIExecutor, *string) {
	t.Helper()

	sourceServer := providertest.NewProviderTestServer(t, source)
	apiServer := providertest.NewProviderTestServer(t, api)
	executor := NewImageTranslateAIExecutor(nil)
	executor.client, executor.baseURL = apiServer.Client(), apiServer.URL
	if upload != nil {
		executor.upload = func(_ context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			upload.token, upload.filename, upload.body, upload.mimeType = token, filename, body, mimeType
			return &models.FileRecord{ID: 9, Filename: filename, Size: int64(len(body))}, nil
		}
	}

	return executor, &sourceServer.URL
}

func TestImageTranslateAITranslateImage(t *testing.T) {
	t.Parallel()

	var gotAuth, gotIdempotency, gotAccept string
	var gotBody map[string]any
	upload := &imagetranslateAIUpload{}
	executor, sourceURL := newImageTranslateAITestExecutor(t,
		func(w http.ResponseWriter, r *http.Request) {
			if accept := r.Header.Get("accept"); accept != "image/jpeg, image/png, image/webp" {
				t.Errorf("source accept = %q", accept)
			}
			_, _ = w.Write(imagetranslateAITestPNG)
		},
		func(w http.ResponseWriter, r *http.Request) {
			gotAuth, gotIdempotency, gotAccept = r.Header.Get("authorization"), r.Header.Get("idempotency-key"), r.Header.Get("accept")
			if r.URL.Path != "/translate/image" {
				t.Errorf("path = %q", r.URL.Path)
			}
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			result := base64.StdEncoding.EncodeToString(imagetranslateAITestPNG)
			_, _ = io.WriteString(w, `{"resultImage":"data:image/png;base64,`+result+`","recordId":"rec_1","remainingCredit":42}`)
		}, upload)

	token := &models.RuntimeToken{}
	out, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID: "imagetranslate_ai.translate_image",
		Input: map[string]any{
			"imageUrl":       *sourceURL + "/image.png",
			"targetLanguage": "zh-tw",
			"mode":           "manga",
			"customPrompt":   "keep names",
			"idempotencyKey": "0b0e1e6e-1c2f-4a3e-9b1f-1c2f4a3e9b1f",
		},
		Credentials: imagetranslateAITestCredentials,
		Token:       token,
	})
	if err != nil {
		t.Fatalf("translate_image: %v", err)
	}
	if gotAuth != "Bearer sk_imagetranslate_test" || gotAccept != "application/json" || gotIdempotency != "0b0e1e6e-1c2f-4a3e-9b1f-1c2f4a3e9b1f" {
		t.Fatalf("headers = auth %q accept %q idempotency %q", gotAuth, gotAccept, gotIdempotency)
	}
	wantImage := "data:image/png;base64," + base64.StdEncoding.EncodeToString(imagetranslateAITestPNG)
	if gotBody["imageBase64"] != wantImage || gotBody["sourceLanguage"] != "auto" || gotBody["targetLanguage"] != "zh-tw" ||
		gotBody["mode"] != "manga" || gotBody["customPrompt"] != "keep names" {
		t.Fatalf("body = %#v", gotBody)
	}
	if upload.token != token || upload.filename != "imagetranslate-result.png" || upload.mimeType != "image/png" {
		t.Fatalf("upload = %#v", upload)
	}
	if !bytes.Equal(upload.body, imagetranslateAITestPNG) {
		t.Fatalf("uploaded body = %v", upload.body)
	}
	payload := out.(map[string]any)
	if payload["recordId"] != "rec_1" || payload["remainingCredit"] != int64(42) {
		t.Fatalf("payload = %#v", payload)
	}
	file := payload["file"].(map[string]any)
	if file["fileId"] != "9" || file["downloadUrl"] != "/v1/files/9" || file["mimeType"] != "image/png" {
		t.Fatalf("file = %#v", file)
	}
}

func TestImageTranslateAIInputErrors(t *testing.T) {
	t.Parallel()

	executor, sourceURL := newImageTranslateAITestExecutor(t,
		func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(imagetranslateAITestPNG)
		},
		func(w http.ResponseWriter, _ *http.Request) {
			t.Errorf("unexpected API request")
		}, &imagetranslateAIUpload{})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing image url", map[string]any{"targetLanguage": "en", "idempotencyKey": "k"}},
		{"non http image url", map[string]any{"imageUrl": "ftp://example.com/a.png", "targetLanguage": "en", "idempotencyKey": "k"}},
		{"missing target", map[string]any{"imageUrl": *sourceURL, "idempotencyKey": "k"}},
		{"auto target", map[string]any{"imageUrl": *sourceURL, "targetLanguage": "AUTO", "idempotencyKey": "k"}},
		{"missing idempotency key", map[string]any{"imageUrl": *sourceURL, "targetLanguage": "en"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
				ActionID: "imagetranslate_ai.translate_image", Input: test.input, Credentials: imagetranslateAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestImageTranslateAISourceRedirectRechecksTarget(t *testing.T) {
	t.Parallel()

	executor := NewImageTranslateAIExecutor(nil)
	redirect := func(ctx context.Context) error {
		request, err := http.NewRequest(http.MethodGet, "http://169.254.169.254/latest/meta-data", nil)
		if err != nil {
			t.Fatal(err)
		}

		return executor.sourceClient(ctx).CheckRedirect(request, []*http.Request{{}})
	}

	if err := redirect(context.Background()); err == nil {
		t.Fatal("redirect to a private address was allowed")
	}
	if err := redirect(aiPrivateNetworkContext()); err != nil {
		t.Fatalf("redirect with private targets allowed: %v", err)
	}
}

func TestImageTranslateAIInvalidSourceImage(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   []byte
	}{
		{"not an image", http.StatusOK, []byte("plain text")},
		{"upstream failure", http.StatusNotFound, imagetranslateAITestPNG},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor, sourceURL := newImageTranslateAITestExecutor(t,
				func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(test.status)
					_, _ = w.Write(test.body)
				},
				func(w http.ResponseWriter, _ *http.Request) {
					t.Errorf("unexpected API request")
				}, &imagetranslateAIUpload{})
			_, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
				ActionID:    "imagetranslate_ai.translate_image",
				Input:       map[string]any{"imageUrl": *sourceURL, "targetLanguage": "en", "idempotencyKey": "k"},
				Credentials: imagetranslateAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestImageTranslateAIInvalidResult(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
		code string
	}{
		{"missing PNG prefix", `{"resultImage":"data:image/jpeg;base64,AAAA","recordId":"r","remainingCredit":1}`, "provider_error"},
		{"empty PNG", `{"resultImage":"data:image/png;base64,","recordId":"r","remainingCredit":1}`, "provider_error"},
		{"missing credit", `{"resultImage":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(imagetranslateAITestPNG) + `","recordId":"r"}`, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor, sourceURL := newImageTranslateAITestExecutor(t,
				func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(imagetranslateAITestPNG) },
				func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, test.body) },
				&imagetranslateAIUpload{})
			_, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
				ActionID:    "imagetranslate_ai.translate_image",
				Input:       map[string]any{"imageUrl": *sourceURL, "targetLanguage": "en", "idempotencyKey": "k"},
				Credentials: imagetranslateAITestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestImageTranslateAIMissingTransit(t *testing.T) {
	t.Parallel()

	executor, sourceURL := newImageTranslateAITestExecutor(t,
		func(w http.ResponseWriter, _ *http.Request) { t.Errorf("unexpected source request") },
		func(w http.ResponseWriter, _ *http.Request) { t.Errorf("unexpected API request") }, nil)

	_, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID:    "imagetranslate_ai.translate_image",
		Input:       map[string]any{"imageUrl": *sourceURL, "targetLanguage": "en", "idempotencyKey": "k"},
		Credentials: imagetranslateAITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "policy_denied", http.StatusForbidden)
}

func TestImageTranslateAIUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"bad request", http.StatusBadRequest, `{"message":"bad image"}`, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor, sourceURL := newImageTranslateAITestExecutor(t,
				func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(imagetranslateAITestPNG) },
				func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(test.status)
					_, _ = io.WriteString(w, test.body)
				}, &imagetranslateAIUpload{})
			_, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
				ActionID:    "imagetranslate_ai.translate_image",
				Input:       map[string]any{"imageUrl": *sourceURL, "targetLanguage": "en", "idempotencyKey": "k"},
				Credentials: imagetranslateAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestImageTranslateAICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewImageTranslateAIExecutor(nil)
	for _, credentials := range []string{"", "not json", `{"apiKey":"wrong"}`, `{"apiKey":"sk_imagetranslate_"}`} {
		_, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
			ActionID:    "imagetranslate_ai.translate_image",
			Input:       map[string]any{"imageUrl": "https://example.com/a.png", "targetLanguage": "en", "idempotencyKey": "k"},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestImageTranslateAIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewImageTranslateAIExecutor(nil)
	_, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{ActionID: "imagetranslate_ai.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
