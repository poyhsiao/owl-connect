package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const doubaoSeedreamTestCredentials = `{"apiKey":"secret"}`

func newDoubaoSeedreamTestExecutor(t *testing.T, handler http.HandlerFunc) *DoubaoSeedreamExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DoubaoSeedreamExecutor{Client: server.Client(), BaseURL: server.URL}
}

func doubaoSeedreamResponse() string {
	return `{
		"model": "doubao-seedream-5-0-260128",
		"created": 1766000000,
		"data": [{"url": "https://example.test/image.png", "size": "2048x2048"}],
		"usage": {"generated_images": 1, "output_tokens": 4096, "total_tokens": 4100}
	}`
}

func TestDoubaoSeedreamGenerateImageDefaults(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newDoubaoSeedreamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/images/generations" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(doubaoSeedreamResponse()))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "doubao_seedream.generate_image",
		Credentials: doubaoSeedreamTestCredentials,
		Input:       map[string]any{"prompt": "a cat"},
	})
	if err != nil {
		t.Fatalf("generate_image: %v", err)
	}

	for key, want := range map[string]any{
		"model":                       doubaoSeedreamDefaultModel,
		"prompt":                      "a cat",
		"size":                        "2K",
		"sequential_image_generation": "disabled",
		"stream":                      false,
		"response_format":             "url",
		"watermark":                   true,
	} {
		if body[key] != want {
			t.Fatalf("%s = %#v, want %#v", key, body[key], want)
		}
	}
	if _, ok := body["image"]; ok {
		t.Fatalf("image sent = %#v", body["image"])
	}
	if _, ok := body["sequential_image_generation_options"]; ok {
		t.Fatalf("options sent = %#v", body["sequential_image_generation_options"])
	}

	record := out.(map[string]any)
	if record["model"] != "doubao-seedream-5-0-260128" {
		t.Fatalf("model = %#v", record["model"])
	}
	if record["createdAt"] != 1766000000 {
		t.Fatalf("createdAt = %#v", record["createdAt"])
	}
	images := record["images"].([]any)
	if len(images) != 1 || images[0].(map[string]any)["url"] != "https://example.test/image.png" {
		t.Fatalf("images = %#v", images)
	}
	usage := record["usage"].(map[string]any)
	if usage["generatedImages"] != 1 || usage["outputTokens"] != 4096 || usage["totalTokens"] != 4100 {
		t.Fatalf("usage = %#v", usage)
	}
}

func TestDoubaoSeedreamGenerateImageOptions(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newDoubaoSeedreamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(doubaoSeedreamResponse()))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "doubao_seedream.generate_image",
		Credentials: doubaoSeedreamTestCredentials,
		Input: map[string]any{
			"prompt":    "a dog",
			"model":     "doubao-seedream-4-0-250828",
			"images":    []any{"https://example.test/source.png"},
			"size":      map[string]any{"width": float64(2048), "height": float64(2048)},
			"maxImages": float64(2),
			"watermark": false,
		},
	})
	if err != nil {
		t.Fatalf("generate_image: %v", err)
	}

	if body["model"] != "doubao-seedream-4-0-250828" {
		t.Fatalf("model = %#v", body["model"])
	}
	if body["size"] != "2048x2048" {
		t.Fatalf("size = %#v", body["size"])
	}
	if body["sequential_image_generation"] != "auto" {
		t.Fatalf("sequential = %#v", body["sequential_image_generation"])
	}
	options := body["sequential_image_generation_options"].(map[string]any)
	if options["max_images"] != float64(2) {
		t.Fatalf("options = %#v", options)
	}
	if body["watermark"] != false {
		t.Fatalf("watermark = %#v", body["watermark"])
	}
	if images := body["image"].([]any); len(images) != 1 {
		t.Fatalf("image = %#v", images)
	}
}

func TestDoubaoSeedreamInputValidation(t *testing.T) {
	t.Parallel()

	executor := newDoubaoSeedreamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name  string
		input map[string]any
	}{
		{name: "missing prompt", input: map[string]any{}},
		{name: "images not array", input: map[string]any{"prompt": "x", "images": "nope"}},
		{name: "images blank entry", input: map[string]any{"prompt": "x", "images": []any{" "}}},
		{name: "maxImages too high", input: map[string]any{"prompt": "x", "maxImages": float64(16)}},
		{name: "pro model multiple", input: map[string]any{"prompt": "x", "model": doubaoSeedreamNoSequential, "maxImages": float64(2)}},
		{name: "size wrong type", input: map[string]any{"prompt": "x", "size": 2048}},
		{name: "size missing height", input: map[string]any{"prompt": "x", "size": map[string]any{"width": float64(2048)}}},
		{name: "size too small", input: map[string]any{"prompt": "x", "size": map[string]any{"width": float64(100), "height": float64(100)}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "doubao_seedream.generate_image",
				Credentials: doubaoSeedreamTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestDoubaoSeedreamInvalidResponses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		body string
	}{
		{name: "invalid json", body: `not json`},
		{name: "non object", body: `[]`},
		{name: "missing usage", body: `{"model":"m","created":1,"data":[]}`},
		{name: "missing model", body: `{"created":1,"data":[],"usage":{"generated_images":1,"output_tokens":2,"total_tokens":3}}`},
		{name: "bad created", body: `{"model":"m","created":"x","data":[],"usage":{"generated_images":1,"output_tokens":2,"total_tokens":3}}`},
		{name: "bad data", body: `{"model":"m","created":1,"data":{},"usage":{"generated_images":1,"output_tokens":2,"total_tokens":3}}`},
		{name: "bad image", body: `{"model":"m","created":1,"data":[{"url":""}],"usage":{"generated_images":1,"output_tokens":2,"total_tokens":3}}`},
		{name: "bad usage", body: `{"model":"m","created":1,"data":[],"usage":{"generated_images":"x"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDoubaoSeedreamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "doubao_seedream.generate_image",
				Credentials: doubaoSeedreamTestCredentials,
				Input:       map[string]any{"prompt": "x"},
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestDoubaoSeedreamUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"error":{"message":"bad key"}}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusNotFound, body: `{"message":"missing"}`, code: "provider_error", want: http.StatusNotFound},
		{status: http.StatusUnprocessableEntity, body: `{"message":"bad"}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newDoubaoSeedreamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "doubao_seedream.generate_image",
				Credentials: doubaoSeedreamTestCredentials,
				Input:       map[string]any{"prompt": "x"},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestDoubaoSeedreamCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newDoubaoSeedreamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "doubao_seedream.generate_image",
			Credentials: credentials,
			Input:       map[string]any{"prompt": "x"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDoubaoSeedreamUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newDoubaoSeedreamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "doubao_seedream.other"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
