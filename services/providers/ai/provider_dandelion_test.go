package ai

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dandelionTestCredentials = `{"apiKey":"dandelion-secret"}`

func newDandelionTestExecutor(t *testing.T, handler http.HandlerFunc) *dandelionExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDandelionExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDandelionActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		want   map[string]string
		body   string
	}{
		{
			action: "dandelion.analyze_sentiment",
			input:  map[string]any{"text": "I love this", "language": "en"},
			path:   "/datatxt/sent/v1/",
			want:   map[string]string{"text": "I love this", "lang": "en", "token": "dandelion-secret"},
		},
		{
			action: "dandelion.extract_entities",
			input: map[string]any{
				"text": "Ada in London", "language": "en", "minimumConfidence": float64(0.7),
				"maximumEntities": float64(5), "include": []any{"uris", "linked_data"}, "country": "GB",
			},
			path: "/datatxt/nex/v1/",
			want: map[string]string{
				"text": "Ada in London", "lang": "en", "min_confidence": "0.7", "top_entities": "5",
				"include": "uris,linked_data", "country": "GB", "token": "dandelion-secret",
			},
		},
		{
			action: "dandelion.compare_text_similarity",
			input:  map[string]any{"firstText": "a", "secondText": "b", "language": "en", "bagOfWords": true},
			path:   "/datatxt/sim/v1/",
			want:   map[string]string{"text1": "a", "text2": "b", "lang": "en", "bow": "true", "token": "dandelion-secret"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotMethod, gotContentType string
			var gotForm url.Values
			executor := newDandelionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotMethod, gotContentType = r.URL.Path, r.Method, r.Header.Get("Content-Type")
				raw, _ := io.ReadAll(r.Body)
				gotForm, _ = url.ParseQuery(string(raw))
				_, _ = io.WriteString(w, `{"units":{}}`)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: dandelionTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotMethod != http.MethodPost {
				t.Fatalf("request = %s %s, want POST %s", gotMethod, gotPath, tc.path)
			}
			if gotContentType != "application/x-www-form-urlencoded" {
				t.Errorf("content-type = %q", gotContentType)
			}
			for key, value := range tc.want {
				if gotForm.Get(key) != value {
					t.Errorf("form[%q] = %q, want %q", key, gotForm.Get(key), value)
				}
			}
			if out == nil {
				t.Fatal("nil result")
			}
		})
	}
}

func TestDandelionDetectLanguageNormalizesResult(t *testing.T) {
	t.Parallel()

	var gotForm url.Values
	executor := newDandelionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(raw))
		_, _ = io.WriteString(w, `{"timestamp":"2026-01-01","time":12,"detectedLangs":[{"lang":"en","confidence":0.98}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "dandelion.detect_language",
		Input:       map[string]any{"text": "Hello", "clean": true},
		Credentials: dandelionTestCredentials,
	})
	if err != nil {
		t.Fatalf("detect_language: %v", err)
	}
	if gotForm.Get("clean") != "true" || gotForm.Get("token") != "dandelion-secret" {
		t.Errorf("form = %v", gotForm)
	}
	payload, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("payload = %#v", out)
	}
	langs, ok := payload["detectedLanguages"].([]any)
	if !ok || len(langs) != 1 {
		t.Fatalf("detectedLanguages = %#v", payload)
	}
	first := langs[0].(map[string]any)
	if first["language"] != "en" || first["confidence"] != 0.98 {
		t.Errorf("normalized language = %#v", first)
	}
	if payload["timestamp"] != "2026-01-01" || payload["time"] != float64(12) {
		t.Errorf("payload = %#v", payload)
	}
}

func TestDandelionValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDandelionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"token dandelion-secret rejected"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dandelion.analyze_sentiment", Input: map[string]any{}, Credentials: dandelionTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dandelion.analyze_sentiment", Input: map[string]any{"text": "hi"}, Credentials: `{"apiKey":""}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dandelion.unknown", Input: map[string]any{}, Credentials: dandelionTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dandelion.analyze_sentiment", Input: map[string]any{"text": "hi"}, Credentials: dandelionTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "dandelion-secret") {
		t.Fatalf("secret not redacted: %v", err)
	}
}
