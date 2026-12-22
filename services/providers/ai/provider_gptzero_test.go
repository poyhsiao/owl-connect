package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const gptzeroTestCredentials = `{"apiKey":"test-key"}`

func newGptzeroTestExecutor(t *testing.T, handler http.HandlerFunc) *gptzeroExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGptzeroExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestGptzeroDetectText(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotBody map[string]any
	executor := newGptzeroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		if r.Method != http.MethodPost || r.URL.Path != "/v2/predict/text" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{
			"version":"2024","scanId":"scan-1",
			"documents":[{
				"document_id":"doc-1","document_classification":"MIXED","result_message":"Mixed",
				"average_generated_prob":0.5,"completely_generated_prob":0.25,"overall_burstiness":12.5,
				"class_probabilities":{"ai":0.25,"human":0.75},"confidence_category":"medium",
				"confidence_score":0.8,"confidence_scores_raw":{"ai":0.1},"writing_stats":{"words":10},
				"paragraphs":[{"completely_generated_prob":0.4,"num_sentences":2,"start_sentence_index":0}],
				"sentences":[{"sentence":"Hello.","generated_prob":0.3,"perplexity":8.5,"highlight_sentence_for_ai":true}]
			}]
		}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "gptzero.detect_text",
		Input:       map[string]any{"document": "Hello world.", "version": "2024"},
		Credentials: gptzeroTestCredentials,
	})
	if err != nil {
		t.Fatalf("detect_text: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("x-api-key = %q", gotKey)
	}
	if gotBody["document"] != "Hello world." || gotBody["version"] != "2024" {
		t.Fatalf("body = %#v", gotBody)
	}
	payload := out.(map[string]any)
	if payload["version"] != "2024" || payload["scanId"] != "scan-1" {
		t.Fatalf("payload = %#v", payload)
	}
	documents := payload["documents"].([]any)
	document := documents[0].(map[string]any)
	if document["classification"] != "MIXED" || document["averageGeneratedProbability"] != 0.5 {
		t.Fatalf("document = %#v", document)
	}
	if _, ok := document["predicted_class"]; ok {
		t.Fatalf("unexpected field: %#v", document)
	}
	paragraph := document["paragraphs"].([]any)[0].(map[string]any)
	if paragraph["sentenceCount"] != 2 || paragraph["startSentenceIndex"] != 0 {
		t.Fatalf("paragraph = %#v", paragraph)
	}
	sentence := document["sentences"].([]any)[0].(map[string]any)
	if sentence["highlightedForAi"] != true || sentence["generatedProbability"] != 0.3 {
		t.Fatalf("sentence = %#v", sentence)
	}
}

func TestGptzeroClassificationFallback(t *testing.T) {
	t.Parallel()

	executor := newGptzeroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"documents":[{"predicted_class":"AI_ONLY","average_generated_prob":"nope","sentences":[],"paragraphs":[]}]}`)
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "gptzero.detect_text",
		Input:       map[string]any{"document": "x"},
		Credentials: gptzeroTestCredentials,
	})
	if err != nil {
		t.Fatalf("detect_text: %v", err)
	}
	document := out.(map[string]any)["documents"].([]any)[0].(map[string]any)
	if document["classification"] != "AI_ONLY" {
		t.Fatalf("classification = %#v", document["classification"])
	}
	if document["averageGeneratedProbability"] != nil {
		t.Fatalf("probability = %#v", document["averageGeneratedProbability"])
	}
}

func TestGptzeroMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"invalid json", `nope`},
		{"not an object", `[]`},
		{"no documents", `{"documents":[]}`},
		{"documents not array", `{"documents":{}}`},
		{"document not object", `{"documents":[1]}`},
		{"paragraph not object", `{"documents":[{"paragraphs":[1]}]}`},
		{"sentence not object", `{"documents":[{"sentences":[1]}]}`},
		{"probability out of range", `{"documents":[{"average_generated_prob":1.5}]}`},
		{"nested probability out of range", `{"documents":[{"sentences":[{"generated_prob":-0.1}]}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newGptzeroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "gptzero.detect_text",
				Input:       map[string]any{"document": "x"},
				Credentials: gptzeroTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestGptzeroUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"detail":"bad document"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newGptzeroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "gptzero.detect_text",
				Input:       map[string]any{"document": "x"},
				Credentials: gptzeroTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestGptzeroInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newGptzeroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gptzero.detect_text", Input: map[string]any{}, Credentials: gptzeroTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gptzero.detect_text", Input: map[string]any{"document": "x"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestGptzeroUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewGptzeroExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gptzero.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
