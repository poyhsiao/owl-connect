package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const speakAITestCredentials = `{"apiKey":"speak-ai-secret"}`

func newSpeakAITestExecutor(t *testing.T, handler http.HandlerFunc) *speakAIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSpeakAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSpeakAIActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, method, path string
		input                map[string]any
		body                 string
	}{
		{"speak_ai.upload_media", http.MethodPost, "/media/upload", map[string]any{"name": "clip", "mediaUrl": "https://example.com/a.mp3", "mediaType": "audio"}, `"url":"https://example.com/a.mp3"`},
		{"speak_ai.list_media", http.MethodGet, "/media?page=2&pageSize=10", map[string]any{"page": 2, "pageSize": 10}, ""},
		{"speak_ai.list_folders", http.MethodGet, "/folder?sortBy=name", map[string]any{"sortBy": "name"}, ""},
		{"speak_ai.get_media_status", http.MethodGet, "/media/status/m1", map[string]any{"mediaId": "m1"}, ""},
		{"speak_ai.get_transcript", http.MethodGet, "/media/transcript/m1", map[string]any{"mediaId": "m1"}, ""},
		{"speak_ai.get_media_insights", http.MethodGet, "/media/insight/m1", map[string]any{"mediaId": "m1"}, ""},
	}
	for _, tc := range cases {
		wantID := strings.HasPrefix(tc.action, "speak_ai.get_") || tc.action == "speak_ai.upload_media"
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSpeakAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/auth/accessToken" {
					if r.Header.Get("x-speakai-key") != "speak-ai-secret" {
						t.Errorf("auth key = %q", r.Header.Get("x-speakai-key"))
					}
					_, _ = w.Write([]byte(`{"data":{"accessToken":"short-lived"}}`))
					return
				}
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("x-access-token") != "short-lived" || r.Header.Get("x-speakai-key") != "speak-ai-secret" {
					t.Errorf("auth headers = %v", r.Header)
				}
				if tc.body != "" {
					var raw map[string]any
					_ = json.NewDecoder(r.Body).Decode(&raw)
					encoded, _ := json.Marshal(raw)
					if !strings.Contains(string(encoded), tc.body) {
						t.Errorf("body = %s, want %q", encoded, tc.body)
					}
				}
				_, _ = w.Write([]byte(`{"data":{"mediaId":"m1","state":"complete","totalCount":1,"pages":1,"mediaList":[{"id":"m1"}],"folders":[]}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: speakAITestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %v, want object", out)
			}
			if wantID && result["mediaId"] != "m1" {
				t.Fatalf("output = %v, want mediaId m1", out)
			}
			if tc.action == "speak_ai.list_media" && result["totalCount"] != 1 {
				t.Fatalf("output = %v, want totalCount 1", out)
			}
			if tc.action == "speak_ai.list_folders" && len(result["folders"].([]any)) != 0 {
				t.Fatalf("output = %v, want empty folders", out)
			}
		})
	}
}

func TestSpeakAIValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSpeakAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/accessToken" {
			_, _ = w.Write([]byte(`{"data":{"accessToken":"short-lived"}}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"speak-ai-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speak_ai.list_media", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speak_ai.upload_media", Credentials: speakAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speak_ai.get_media_status", Credentials: speakAITestCredentials, Input: map[string]any{"mediaId": "m1"}})
	if err == nil || strings.Contains(err.Error(), "speak-ai-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "speak_ai.unknown", Credentials: speakAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
