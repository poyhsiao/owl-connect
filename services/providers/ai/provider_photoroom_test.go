package ai

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const photoroomTestCredentials = `{"apiKey":"test-key"}`

var photoroomTestPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}

type photoroomUpload struct {
	token    *models.RuntimeToken
	filename string
	body     []byte
	mimeType string
}

func newPhotoroomTestExecutor(t *testing.T, handler http.HandlerFunc, upload *photoroomUpload) *photoroomExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPhotoroomExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.upload = func(_ context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		upload.token, upload.filename, upload.body, upload.mimeType = token, filename, body, mimeType
		return &models.FileRecord{ID: 7, Filename: filename, Size: int64(len(body))}, nil
	}

	return executor
}

func TestPhotoroomEditProductImage(t *testing.T) {
	t.Parallel()

	var gotKey, gotAccept, gotShadows string
	var gotQuery url.Values
	upload := &photoroomUpload{}
	executor := newPhotoroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotAccept, gotShadows = r.Header.Get("x-api-key"), r.Header.Get("accept"), r.Header.Get("pr-ai-shadows-model-version")
		gotQuery = r.URL.Query()
		if r.URL.Path != "/v2/edit" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write(photoroomTestPNG)
	}, upload)

	token := &models.RuntimeToken{}
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "photoroom.edit_product_image",
		Input: map[string]any{
			"imageUrl":     " https://example.com/product.png ",
			"background":   map[string]any{"type": "ai", "prompt": "marble table", "seed": float64(3), "expandPromptMode": "ai.auto"},
			"shadowStyle":  "soft",
			"lightingMode": "ai.auto",
			"beautifyMode": "ai.food",
			"beautifySeed": float64(2),
			"outline":      map[string]any{"color": "FFF", "width": 0.02},
			"canvas":       map[string]any{"width": float64(100), "height": float64(200), "padding": 0.1},
			"outputFormat": "webp",
			"outputDpi":    float64(144),
		},
		Credentials: photoroomTestCredentials,
		Token:       token,
	})
	if err != nil {
		t.Fatalf("edit_product_image: %v", err)
	}
	if gotKey != "test-key" || gotAccept != "image/png, image/jpeg, image/webp, application/json" {
		t.Fatalf("headers = key %q, accept %q", gotKey, gotAccept)
	}
	if gotShadows != photoroomAIShadowsModelVersion {
		t.Fatalf("shadow header = %q", gotShadows)
	}
	for name, want := range map[string]string{
		"imageUrl":                     "https://example.com/product.png",
		"removeBackground":             "true",
		"background.prompt":            "marble table",
		"background.seed":              "3",
		"background.expandPrompt.mode": "ai.auto",
		"shadow.mode":                  "ai.preset-soft",
		"lighting.mode":                "ai.auto",
		"beautify.mode":                "ai.food",
		"beautify.seed":                "2",
		"outline.color":                "FFF",
		"outline.width":                "0.02",
		"outputSize":                   "100x200",
		"padding":                      "0.1",
		"export.format":                "webp",
		"export.dpi":                   "144",
	} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	if upload.token != token || upload.filename != "photoroom-product-image.png" || upload.mimeType != "image/png" {
		t.Fatalf("upload = %#v", upload)
	}
	if !bytes.Equal(upload.body, photoroomTestPNG) {
		t.Fatalf("uploaded body = %v", upload.body)
	}
	payload := out.(map[string]any)
	if payload["humanReviewRecommended"] != true {
		t.Fatalf("humanReviewRecommended = %#v", payload["humanReviewRecommended"])
	}
	file := payload["file"].(map[string]any)
	if file["fileId"] != "7" || file["downloadUrl"] != "/v1/files/7" || file["mimeType"] != "image/png" {
		t.Fatalf("file = %#v", file)
	}
}

func TestPhotoroomBackgroundVariants(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name       string
		background map[string]any
		want       map[string]string
	}{
		{"keep", map[string]any{"type": "keep", "blurMode": "gaussian", "blurRadius": 0.01},
			map[string]string{"removeBackground": "false", "background.blur.mode": "gaussian", "background.blur.radius": "0.01"}},
		{"color", map[string]any{"type": "color", "color": "FFFFFF"},
			map[string]string{"removeBackground": "true", "background.color": "FFFFFF"}},
		{"image", map[string]any{"type": "image", "imageUrl": "https://example.com/bg.png", "scaling": "fit"},
			map[string]string{"removeBackground": "true", "background.imageUrl": "https://example.com/bg.png", "background.scaling": "fit"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var gotQuery url.Values
			upload := &photoroomUpload{}
			executor := newPhotoroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotQuery = r.URL.Query()
				_, _ = w.Write(photoroomTestPNG)
			}, upload)
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "photoroom.edit_product_image",
				Input:       map[string]any{"imageUrl": "https://example.com/p.png", "background": test.background},
				Credentials: photoroomTestCredentials,
				Token:       &models.RuntimeToken{},
			})
			if err != nil {
				t.Fatalf("edit_product_image: %v", err)
			}
			for name, want := range test.want {
				if got := gotQuery.Get(name); got != want {
					t.Errorf("query %s = %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestPhotoroomInputErrors(t *testing.T) {
	t.Parallel()

	executor := newPhotoroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	}, &photoroomUpload{})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing image url", map[string]any{"background": map[string]any{"type": "keep"}}},
		{"missing background", map[string]any{"imageUrl": "https://example.com/p.png"}},
		{"missing background type", map[string]any{"imageUrl": "https://example.com/p.png", "background": map[string]any{}}},
		{"unsupported background", map[string]any{"imageUrl": "https://example.com/p.png", "background": map[string]any{"type": "magic"}}},
		{"missing color", map[string]any{"imageUrl": "https://example.com/p.png", "background": map[string]any{"type": "color"}}},
		{"unsupported shadow", map[string]any{"imageUrl": "https://example.com/p.png", "background": map[string]any{"type": "keep"}, "shadowStyle": "fancy"}},
		{"outline without color", map[string]any{"imageUrl": "https://example.com/p.png", "background": map[string]any{"type": "keep"}, "outline": map[string]any{}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "photoroom.edit_product_image", Input: test.input, Credentials: photoroomTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestPhotoroomInvalidImageBytes(t *testing.T) {
	t.Parallel()

	executor := newPhotoroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "not an image")
	}, &photoroomUpload{})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "photoroom.edit_product_image",
		Input:       map[string]any{"imageUrl": "https://example.com/p.png", "background": map[string]any{"type": "keep"}},
		Credentials: photoroomTestCredentials,
		Token:       &models.RuntimeToken{},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestPhotoroomUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, "provider_error", 502},
		{"payment required", http.StatusPaymentRequired, `{"message":"no credits"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"message":"bad image"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newPhotoroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}, &photoroomUpload{})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "photoroom.edit_product_image",
				Input:       map[string]any{"imageUrl": "https://example.com/p.png", "background": map[string]any{"type": "keep"}},
				Credentials: photoroomTestCredentials,
				Token:       &models.RuntimeToken{},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestPhotoroomCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newPhotoroomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	}, &photoroomUpload{})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "photoroom.edit_product_image",
			Input:       map[string]any{"imageUrl": "https://example.com/p.png", "background": map[string]any{"type": "keep"}},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestPhotoroomUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewPhotoroomExecutor(nil)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "photoroom.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestPhotoroomMissingTransitStorage(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(photoroomTestPNG)
	})
	executor := NewPhotoroomExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "photoroom.edit_product_image",
		Input:       map[string]any{"imageUrl": "https://example.com/p.png", "background": map[string]any{"type": "keep"}},
		Credentials: photoroomTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "policy_denied")
}
