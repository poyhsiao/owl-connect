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

const octenTestCredentials = `{"apiKey":"octen-secret"}`

func newOctenTestExecutor(t *testing.T, handler http.HandlerFunc) *octenExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOctenExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOctenActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		body   map[string]any
	}{
		{"octen.search", map[string]any{"query": "cats", "count": 5}, http.MethodPost, "/search", map[string]any{"query": "cats", "count": float64(5)}},
		{"octen.broad_search", map[string]any{"query": "cats"}, http.MethodPost, "/broad-search", map[string]any{"query": "cats"}},
		{"octen.search_news", map[string]any{"query": "news"}, http.MethodPost, "/news-search", map[string]any{"query": "news"}},
		{"octen.search_business", map[string]any{"query": "acme"}, http.MethodPost, "/business-search", map[string]any{"query": "acme"}},
		{"octen.search_images", map[string]any{"inputs": []any{"cat"}}, http.MethodPost, "/image-search", map[string]any{"inputs": []any{"cat"}}},
		{"octen.search_videos", map[string]any{"inputs": []any{"cat"}}, http.MethodPost, "/video-search", map[string]any{"inputs": []any{"cat"}}},
		{"octen.extract", map[string]any{"urls": []any{"https://example.com"}}, http.MethodPost, "/extract", map[string]any{"urls": []any{"https://example.com"}}},
		{"octen.embed_text", map[string]any{"input": []any{"hello"}}, http.MethodPost, "/embedding", map[string]any{"input": []any{"hello"}}},
		{"octen.embed_multimodal", map[string]any{"model": "octen-vl-embedding", "input": map[string]any{"text": "hi"}}, http.MethodPost, "/vl-embedding", map[string]any{"model": "octen-vl-embedding", "input": map[string]any{"text": "hi"}}},
		{"octen.chat", map[string]any{"model": "openai/gpt-5.4", "messages": []any{map[string]any{"role": "user", "content": "hi"}}}, http.MethodPost, "/v1/chat/completions", map[string]any{"model": "openai/gpt-5.4", "messages": []any{map[string]any{"role": "user", "content": "hi"}}, "stream": false}},
		{"octen.messages", map[string]any{"model": "openai/gpt-5.4", "max_tokens": 10, "messages": []any{map[string]any{"role": "user", "content": "hi"}}}, http.MethodPost, "/v1/messages", map[string]any{"model": "openai/gpt-5.4", "max_tokens": float64(10), "messages": []any{map[string]any{"role": "user", "content": "hi"}}, "stream": false}},
		{"octen.answer", map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hi"}}}, http.MethodPost, "/answer", map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hi"}}, "stream": false}},
		{"octen.research", map[string]any{"tier": "lite"}, http.MethodPost, "/v1/research", map[string]any{"tier": "lite"}},
		{"octen.generate_images", map[string]any{"model": "openai/gpt-image-2.5-flare", "prompt": "cat"}, http.MethodPost, "/v1/images/generations", map[string]any{"model": "openai/gpt-image-2.5-flare", "prompt": "cat", "stream": false}},
		{"octen.generate_video", map[string]any{"model": "minimax/minimax-h3", "prompt": "cat"}, http.MethodPost, "/v1/videos", map[string]any{"model": "minimax/minimax-h3", "prompt": "cat"}},
		{"octen.generate_grounded", map[string]any{"modality": "image", "prompt": "cat"}, http.MethodPost, "/v1/grounded-generation", map[string]any{"modality": "image", "prompt": "cat"}},
		{"octen.get_video", map[string]any{"id": "v1"}, http.MethodGet, "/v1/videos/v1", nil},
		{"octen.get_grounded_generation", map[string]any{"generation_id": "g1"}, http.MethodGet, "/v1/grounded-generation/g1", nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOctenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("got %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if r.Header.Get("x-api-key") != "octen-secret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
				}
				if tc.body != nil {
					var got map[string]any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					have, _ := json.Marshal(got)
					if string(have) != string(want) {
						t.Errorf("body = %s, want %s", have, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"code":0,"msg":"ok","status":"completed","id":"v1","generation_id":"g1","data":{}}`))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: octenTestCredentials,
				Input:       tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
		})
	}
}

func TestOctenValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOctenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/search" {
			_, _ = w.Write([]byte(`{"code":401,"msg":"Invalid API Key octen-secret"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":429,"msg":"slow down"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"octen.search", nil},
		{"octen.chat", nil},
		{"octen.answer", nil},
		{"octen.get_video", nil},
		{"octen.get_grounded_generation", nil},
		{"octen.extract", nil},
		{"octen.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: octenTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "octen.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "octen.embed_text",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "octen.search",
		Credentials: octenTestCredentials,
		Input:       map[string]any{"query": "cats"},
	})
	if err == nil || strings.Contains(err.Error(), "octen-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "octen.embed_text",
		Credentials: octenTestCredentials,
		Input:       map[string]any{"input": []any{"hi"}},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
