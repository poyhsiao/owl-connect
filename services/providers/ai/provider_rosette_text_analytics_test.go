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

const rosetteTestCredentials = `{"apiKey":"rosette-secret"}`

func newRosetteTestExecutor(t *testing.T, handler http.HandlerFunc) *rosetteTextAnalyticsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRosetteTextAnalyticsExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRosetteTextAnalyticsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		wantPath string
		response string
		check    func(t *testing.T, out any)
	}{
		{
			action: "rosette_text_analytics.identify_language", wantPath: "/language",
			response: `{"languageDetections":[{"language":"eng","confidence":0.99}]}`,
			check: func(t *testing.T, out any) {
				detections := out.(map[string]any)["languageDetections"].([]any)
				if len(detections) != 1 {
					t.Fatalf("unexpected detections: %v", detections)
				}
			},
		},
		{
			action: "rosette_text_analytics.analyze_sentiment", wantPath: "/sentiment",
			response: `{"document":{"label":"POS","confidence":0.8},"entities":[]}`,
			check: func(t *testing.T, out any) {
				doc := out.(map[string]any)["document"].(map[string]any)
				if doc["label"] != "POS" {
					t.Fatalf("unexpected document: %v", doc)
				}
			},
		},
		{
			action: "rosette_text_analytics.extract_entities", wantPath: "/entities",
			response: `{"entitiesResponse":[{"type":"PERSON","mention":"Ada"}]}`,
			check: func(t *testing.T, out any) {
				entities := out.(map[string]any)["entitiesResponse"].([]any)
				if len(entities) != 1 {
					t.Fatalf("unexpected entities: %v", entities)
				}
			},
		},
		{
			action: "rosette_text_analytics.identify_tokens", wantPath: "/tokens",
			response: `{"tokens":["Hello","world"]}`,
			check: func(t *testing.T, out any) {
				tokens := out.(map[string]any)["tokens"].([]string)
				if len(tokens) != 2 || tokens[0] != "Hello" {
					t.Fatalf("unexpected tokens: %v", tokens)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRosetteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath || r.Header.Get("X-BabelStreetAPI-Key") != "rosette-secret" {
					t.Errorf("request = %s %s key=%q", r.Method, r.URL.Path, r.Header.Get("X-BabelStreetAPI-Key"))
				}
				body := map[string]any{}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				if body["content"] != "Hello world" {
					t.Errorf("body content = %v", body["content"])
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: rosetteTestCredentials, Input: map[string]any{"content": "Hello world"},
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out)
		})
	}
}

func TestRosetteValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRosetteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"rosette-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rosette_text_analytics.analyze_sentiment", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rosette_text_analytics.analyze_sentiment", Credentials: rosetteTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rosette_text_analytics.analyze_sentiment", Credentials: rosetteTestCredentials,
		Input: map[string]any{"content": "Hello"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "rosette-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rosette_text_analytics.unknown", Credentials: rosetteTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
