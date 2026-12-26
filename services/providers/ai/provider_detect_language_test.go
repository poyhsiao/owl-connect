package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const detectLanguageTestCredentials = `{"apiKey":"dl-secret"}`

func newDetectLanguageTestExecutor(t *testing.T, handler http.HandlerFunc) *detectLanguageExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &detectLanguageExecutor{client: server.Client(), baseURL: server.URL + "/v3"}
}

func TestDetectLanguageDetectText(t *testing.T) {
	t.Parallel()

	executor := newDetectLanguageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v3/detect" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer dl-secret" {
			t.Errorf("Authorization = %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"q":"bonjour"}` {
			t.Errorf("body = %s", body)
		}
		_, _ = io.WriteString(w, `[{"language":"fr","score":0.99}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "detect_language.detect_text",
		Credentials: detectLanguageTestCredentials,
		Input:       map[string]any{"text": "bonjour"},
	})
	if err != nil {
		t.Fatalf("detect_text: %v", err)
	}
	detections := out.(map[string]any)["detections"].([]any)
	if len(detections) != 1 || detections[0].(map[string]any)["language"] != "fr" {
		t.Errorf("detections = %#v", detections)
	}
}

func TestDetectLanguageActionsAndValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		action     string
		input      map[string]any
		path       string
		method     string
		response   string
		wantKey    string
		wantStatus int
		wantError  string
	}{
		{
			name:     "detect_texts",
			action:   "detect_language.detect_texts",
			input:    map[string]any{"texts": []any{"hello", "hola"}},
			path:     "/v3/detect-batch",
			method:   http.MethodPost,
			response: `[[{"language":"en","score":0.9}],[{"language":"es","score":0.8}]]`,
			wantKey:  "results",
		},
		{
			name:     "get_account_status",
			action:   "detect_language.get_account_status",
			path:     "/v3/account/status",
			method:   http.MethodGet,
			response: `{"date":"2026-01-01","requests":10,"bytes":100,"plan":"FREE","plan_expires":null,"daily_requests_limit":100,"daily_bytes_limit":1000,"status":"ACTIVE"}`,
			wantKey:  "status",
		},
		{
			name:     "list_languages",
			action:   "detect_language.list_languages",
			path:     "/v3/languages",
			method:   http.MethodGet,
			response: `[{"code":"en","name":"English"}]`,
			wantKey:  "languages",
		},
		{
			name:       "missing text",
			action:     "detect_language.detect_text",
			input:      map[string]any{},
			wantError:  "text",
			wantStatus: 422,
		},
		{
			name:       "empty texts",
			action:     "detect_language.detect_texts",
			input:      map[string]any{"texts": []any{}},
			wantError:  "texts",
			wantStatus: 422,
		},
		{
			name:       "unknown action",
			action:     "detect_language.unknown",
			wantError:  "not supported",
			wantStatus: 404,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDetectLanguageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if test.path != "" && (r.Method != test.method || r.URL.Path != test.path) {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: detectLanguageTestCredentials,
				Input:       test.input,
			})
			if test.wantError != "" {
				providertest.AssertRuntimeCode(t, err, map[int]string{422: contract.ErrInvalidInput.Code, 404: contract.ErrActionNotFound.Code}[test.wantStatus])
				if !strings.Contains(err.Error(), test.wantError) {
					t.Errorf("error = %v, want %q", err, test.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDetectLanguageCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDetectLanguageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad dl-secret"}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "detect_language.list_languages",
		Credentials: detectLanguageTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dl-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "detect_language.list_languages",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
}
