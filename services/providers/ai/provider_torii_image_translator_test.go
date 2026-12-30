package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const toriiImageTranslatorTestCredentials = `{"apiKey":"torii-translate-secret"}`

var toriiImageTranslatorPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}

func newToriiImageTranslatorTestExecutor(t *testing.T, source, api http.HandlerFunc, uploaded *[]byte) (*toriiImageTranslatorExecutor, string) {
	t.Helper()
	sourceServer := providertest.NewProviderTestServer(t, source)
	apiServer := providertest.NewProviderTestServer(t, api)
	executor := NewToriiImageTranslatorExecutor(nil)
	executor.client, executor.baseURL = apiServer.Client(), apiServer.URL
	executor.upload = func(_ context.Context, _ *models.RuntimeToken, _ string, body []byte, mimeType string) (*models.FileRecord, error) {
		if mimeType != "image/png" {
			t.Errorf("upload mimeType = %q", mimeType)
		}
		*uploaded = append([]byte(nil), body...)
		return &models.FileRecord{ID: 7, Filename: "output.png", Size: int64(len(body))}, nil
	}
	return executor, sourceServer.URL
}

func TestToriiImageTranslatorActions(t *testing.T) {
	t.Parallel()

	sourceImage := func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(toriiImageTranslatorPNG)
	}
	pngDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(toriiImageTranslatorPNG)

	apiHandler := func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer torii-translate-secret" {
			t.Errorf("authorization = %q", got)
		}
		w.Header().Set("credits", "42")
		switch r.URL.Path {
		case "/api/credits":
			_, _ = w.Write([]byte(`{"credits":42}`))
		case "/api/upload":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart form: %v", err)
			}
			if r.FormValue("target_lang") != "zh-TW" || r.FormValue("translator") != "gemini-3.1-flash-lite" {
				t.Errorf("form = target_lang %q translator %q", r.FormValue("target_lang"), r.FormValue("translator"))
			}
			if _, _, err := r.FormFile("file"); err != nil {
				t.Errorf("file part: %v", err)
			}
			_, _ = w.Write([]byte(`{"image":"` + pngDataURL + `","text":[{"text":"hello"}],"context":"comic"}`))
		case "/api/ocr":
			_, _ = w.Write([]byte(`[{"text":"hello"}]`))
		case "/api/inpaint":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart form: %v", err)
			}
			if _, _, err := r.FormFile("image"); err != nil {
				t.Errorf("image part: %v", err)
			}
			if _, _, err := r.FormFile("mask"); err != nil {
				t.Errorf("mask part: %v", err)
			}
			_, _ = w.Write([]byte(`{"image":"` + pngDataURL + `"}`))
		case "/api/typeset":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart form: %v", err)
			}
			var boxes []map[string]any
			if err := json.Unmarshal([]byte(r.FormValue("text_boxes")), &boxes); err != nil {
				t.Errorf("text_boxes = %v", err)
			}
			if len(boxes) != 1 || boxes[0]["text_color"] != "#000000" {
				t.Errorf("boxes = %v", boxes)
			}
			_, _ = w.Write([]byte(`{"image":"` + pngDataURL + `"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}

	var uploaded []byte
	executor, sourceURL := newToriiImageTranslatorTestExecutor(t, sourceImage, apiHandler, &uploaded)

	credits, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID: "torii_image_translator.get_credits", Credentials: toriiImageTranslatorTestCredentials,
	})
	if err != nil || credits.(map[string]any)["credits"] != float64(42) {
		t.Fatalf("get_credits = %v, %v", credits, err)
	}

	out, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID: "torii_image_translator.translate_image", Credentials: toriiImageTranslatorTestCredentials,
		Input: map[string]any{"imageUrl": sourceURL + "/in.png", "targetLanguage": "zh-TW"},
	})
	if err != nil {
		t.Fatalf("translate_image: %v", err)
	}
	record := out.(map[string]any)
	if !bytes.Equal(uploaded, toriiImageTranslatorPNG) || record["creditsRemaining"] != float64(42) {
		t.Fatalf("translate_image = %#v", record)
	}
	if file := record["translatedImage"].(map[string]any); file["fileId"] != "7" {
		t.Fatalf("file = %#v", file)
	}

	out, err = executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID: "torii_image_translator.extract_text", Credentials: toriiImageTranslatorTestCredentials,
		Input: map[string]any{"imageUrl": sourceURL + "/in.png"},
	})
	if err != nil || len(out.(map[string]any)["paragraphs"].([]any)) != 1 {
		t.Fatalf("extract_text = %v, %v", out, err)
	}

	out, err = executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID: "torii_image_translator.inpaint_image", Credentials: toriiImageTranslatorTestCredentials,
		Input: map[string]any{"imageUrl": sourceURL + "/in.png", "maskUrl": sourceURL + "/mask.png"},
	})
	if err != nil || out.(map[string]any)["image"] == nil {
		t.Fatalf("inpaint_image = %v, %v", out, err)
	}

	out, err = executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID: "torii_image_translator.typeset_image", Credentials: toriiImageTranslatorTestCredentials,
		Input: map[string]any{"imageUrl": sourceURL + "/in.png", "textBoxes": []any{map[string]any{"x": 1, "textColor": "#000000"}}},
	})
	if err != nil || out.(map[string]any)["image"] == nil {
		t.Fatalf("typeset_image = %v, %v", out, err)
	}
}

func TestToriiImageTranslatorValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor, _ := newToriiImageTranslatorTestExecutor(t,
		func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(toriiImageTranslatorPNG)
		},
		func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"torii-translate-secret rejected"}`))
		}, new([]byte),
	)

	_, err := executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{ActionID: "torii_image_translator.get_credits", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID: "torii_image_translator.translate_image", Credentials: toriiImageTranslatorTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{
		ActionID: "torii_image_translator.typeset_image", Credentials: toriiImageTranslatorTestCredentials,
		Input: map[string]any{"imageUrl": "http://127.0.0.1/in.png", "textBoxes": []any{}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{ActionID: "torii_image_translator.get_credits", Credentials: toriiImageTranslatorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "torii-translate-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(aiPrivateNetworkContext(), contract.ExecuteRequest{ActionID: "torii_image_translator.unknown", Credentials: toriiImageTranslatorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
