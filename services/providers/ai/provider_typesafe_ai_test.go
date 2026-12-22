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

func TestTypesafeAIExecutor(t *testing.T) {
	t.Parallel()

	var evaluateBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"models":[{"name":"jev","description":"reasoning","release_date":"2026-01-01"}]}`)
		case "/v1/systemone":
			_ = json.NewDecoder(r.Body).Decode(&evaluateBody)
			_, _ = io.WriteString(w, `{"model":"jev","answers":{"q1":{"type":"noul","noul":0.8}},"usage":{"input_tokens":10,"output_tokens":5}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewTypesafeAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "typesafe_ai.list_models",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}
	models := out.(map[string]any)["models"].([]any)
	if len(models) != 1 || models[0].(map[string]any)["releaseDate"] != "2026-01-01" {
		t.Fatalf("models = %#v", models)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "typesafe_ai.evaluate",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"questions": map[string]any{"q1": map[string]any{"type": "noul"}}},
	})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if evaluateBody["model"] != "jev-latest" {
		t.Fatalf("body = %#v", evaluateBody)
	}
	usage := out.(map[string]any)["usage"].(map[string]any)
	if usage["input_tokens"] != 10 || usage["output_tokens"] != 5 {
		t.Fatalf("usage = %#v", usage)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "typesafe_ai.evaluate",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"questions": "nope"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "typesafe_ai.list_models"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "typesafe_ai.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	mismatchServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"model":"jev","answers":{"q1":{"type":"choice","choice":"a","confidence":1,"probabilities":{}}},"usage":{"input_tokens":1,"output_tokens":1}}`)
	})
	executor.client, executor.baseURL = mismatchServer.Client(), mismatchServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "typesafe_ai.evaluate",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"questions": map[string]any{"q1": map[string]any{"type": "noul"}}},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"slow"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "typesafe_ai.list_models", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}
