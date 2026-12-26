package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const screenshotbaseTestCredentials = `{"apiKey":"sb-secret"}`

func newScreenshotbaseTestExecutor(t *testing.T, handler http.HandlerFunc) *screenshotbaseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScreenshotbaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestScreenshotbaseActions(t *testing.T) {
	t.Parallel()

	executor := newScreenshotbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "sb-secret" {
			t.Errorf("apikey = %s", r.Header.Get("apikey"))
		}
		switch r.URL.Path {
		case "/v1/status":
			_, _ = w.Write([]byte(`{"account_id":42,"quotas":{"month":{"total":100,"used":3,"remaining":97}}}`))
		case "/v1/take":
			if got := r.URL.Query().Get("url"); got != "https://example.com" {
				t.Errorf("url = %s", got)
			}
			if got := r.URL.Query().Get("upload"); got != "true" {
				t.Errorf("upload = %s", got)
			}
			if got := r.URL.Query()["hide_selectors[]"]; len(got) != 2 || got[0] != ".a" || got[1] != ".b" {
				t.Errorf("hide_selectors[] = %v", got)
			}
			_, _ = w.Write([]byte(`{"url":"https://cdn.example.com/shot.png"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotbase.get_quota_status", Credentials: screenshotbaseTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_quota_status: %v", err)
	}
	status := out.(map[string]any)
	if status["accountId"] != 42 || status["month"].(map[string]any)["remaining"] != 97 {
		t.Fatalf("quota = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotbase.take_screenshot", Credentials: screenshotbaseTestCredentials,
		Input: map[string]any{"url": "https://example.com", "hideSelectors": []any{".a", ".b"}, "fullPage": true},
	})
	if err != nil {
		t.Fatalf("take_screenshot: %v", err)
	}
	if out.(map[string]any)["url"] != "https://cdn.example.com/shot.png" {
		t.Fatalf("take_screenshot = %#v", out)
	}
}

func TestScreenshotbaseValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newScreenshotbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad sb-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotbase.get_quota_status", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotbase.take_screenshot", Credentials: screenshotbaseTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotbase.get_quota_status", Credentials: screenshotbaseTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "screenshotbase.unknown", Credentials: screenshotbaseTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
