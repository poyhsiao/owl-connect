package ai

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const removeBgTestCredentials = `{"apiKey":"remove-secret"}`

var removeBgTestPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}

type removeBgUpload struct {
	filename string
	body     []byte
	mimeType string
}

func newRemoveBGTestExecutor(t *testing.T, handler http.HandlerFunc, upload *removeBgUpload) *removeBgExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRemoveBGExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL
	if upload != nil {
		executor.upload = func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			upload.filename, upload.body, upload.mimeType = filename, body, mimeType
			return &models.FileRecord{ID: 11, Filename: filename, Size: int64(len(body))}, nil
		}
	}

	return executor
}

func TestRemoveBGGetAccount(t *testing.T) {
	t.Parallel()

	executor := newRemoveBGTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/account" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Api-Key") != "remove-secret" {
			t.Errorf("api key header missing")
		}
		_, _ = w.Write([]byte(`{"data":{"attributes":{"credits":{"total":100,"subscription":50},"api":{"free_calls":1,"sizes":"small"}}}}`))
	}, nil)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "remove_bg.get_account", Credentials: removeBgTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %T", out)
	}
	credits, _ := result["credits"].(map[string]any)
	if credits["total"] != float64(100) {
		t.Fatalf("credits = %v", credits)
	}
}

func TestRemoveBGSubmitImprovement(t *testing.T) {
	t.Parallel()

	executor := newRemoveBGTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/improve" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		if r.FormValue("image_url") != "https://example.com/a.png" || r.FormValue("tag") != "bad" {
			t.Errorf("form = %v", r.MultipartForm.Value)
		}
		_, _ = w.Write([]byte(`{"id":"imp-1"}`))
	}, nil)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "remove_bg.submit_improvement", Credentials: removeBgTestCredentials,
		Input: map[string]any{"imageUrl": "https://example.com/a.png", "tag": "bad"},
	})
	if err != nil {
		t.Fatalf("submit_improvement: %v", err)
	}
	if result := out.(map[string]any); result["id"] != "imp-1" {
		t.Fatalf("output = %v", result)
	}
}

func TestRemoveBGRemoveBackground(t *testing.T) {
	t.Parallel()

	upload := &removeBgUpload{}
	executor := newRemoveBGTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/removebg" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		if r.FormValue("image_file_b64") != "aGVsbG8=" || r.FormValue("bg_color") != "ff0000" || r.FormValue("crop") != "true" {
			t.Errorf("form = %v", r.MultipartForm.Value)
		}
		w.Header().Set("content-type", "image/png")
		w.Header().Set("X-Width", "120")
		_, _ = w.Write(removeBgTestPNG)
	}, upload)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "remove_bg.remove_background", Credentials: removeBgTestCredentials,
		Input: map[string]any{
			"contentBase64": "aGVsbG8=", "backgroundColor": "ff0000", "crop": true,
		},
	})
	if err != nil {
		t.Fatalf("remove_background: %v", err)
	}
	result := out.(map[string]any)
	if result["contentType"] != "image/png" || result["contentLength"] != len(removeBgTestPNG) || result["width"] != 120 {
		t.Fatalf("result = %v", result)
	}
	if upload.filename != "remove-bg-result.png" || string(upload.body) != string(removeBgTestPNG) {
		t.Fatalf("upload = %+v", upload)
	}
}

func TestRemoveBGJSONResultAndErrors(t *testing.T) {
	t.Parallel()

	upload := &removeBgUpload{}
	jsonExecutor := newRemoveBGTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"result_b64":"`+base64.StdEncoding.EncodeToString(removeBgTestPNG)+`","foreground_top":4}}`)
	}, upload)
	if _, err := jsonExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "remove_bg.remove_background", Credentials: removeBgTestCredentials,
		Input: map[string]any{"imageUrl": "https://example.com/a.png"},
	}); err != nil {
		t.Fatalf("json result: %v", err)
	}
	if string(upload.body) != string(removeBgTestPNG) || upload.mimeType != "image/png" {
		t.Fatalf("upload = %+v", upload)
	}

	executor := newRemoveBGTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":[{"title":"Forbidden","detail":"remove-secret rejected"}]}`))
	}, nil)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "remove_bg.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "remove_bg.remove_background", Credentials: removeBgTestCredentials,
		Input: map[string]any{"imageUrl": "https://example.com/a.png", "contentBase64": "aGVsbG8="},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "remove_bg.get_account", Credentials: removeBgTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "remove-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "remove_bg.unknown", Credentials: removeBgTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
