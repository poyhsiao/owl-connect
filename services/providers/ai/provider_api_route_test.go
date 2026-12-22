package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const apiRouteTestCredentials = `{"apiKey":"secret"}`

func newAPIRouteTestExecutor(t *testing.T, handler http.HandlerFunc) *APIRouteExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &APIRouteExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestAPIRouteCreateChatCompletion(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newAPIRouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"id":"cmpl-1","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hi"}}],"usage":{"total_tokens":3}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_route.create_chat_completion",
		Credentials: apiRouteTestCredentials,
		Input: map[string]any{
			"model":       "some-model",
			"messages":    []any{map[string]any{"role": "user", "content": "hello"}},
			"temperature": float64(0.5),
		},
	})
	if err != nil {
		t.Fatalf("create_chat_completion: %v", err)
	}

	if body["model"] != "some-model" {
		t.Fatalf("model = %#v", body["model"])
	}
	if body["temperature"] != float64(0.5) {
		t.Fatalf("temperature = %#v", body["temperature"])
	}
	record := out.(map[string]any)
	if record["id"] != "cmpl-1" {
		t.Fatalf("output = %#v", record)
	}
}

func TestAPIRouteListModels(t *testing.T) {
	t.Parallel()

	executor := newAPIRouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/models" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"},{"id":"m2"}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_route.list_models",
		Credentials: apiRouteTestCredentials,
		Input:       map[string]any{},
	})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}

	if models := out.(map[string]any)["data"].([]any); len(models) != 2 {
		t.Fatalf("models = %#v", models)
	}
}

func TestAPIRouteRejectsStreaming(t *testing.T) {
	t.Parallel()

	executor := newAPIRouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_route.create_chat_completion",
		Credentials: apiRouteTestCredentials,
		Input:       map[string]any{"model": "m", "messages": []any{}, "stream": true},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestAPIRouteCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAPIRouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "api_route.list_models",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAPIRouteUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"error":{"message":"slow down"}}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"error":{"message":"bad key"}}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusBadRequest, body: `{"message":"bad"}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAPIRouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "api_route.list_models",
				Credentials: apiRouteTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAPIRouteInvalidResponses(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"invalid json":     `not json`,
		"array":            `[]`,
		"models not array": `{"data":{}}`,
		"models missing":   `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			executor := newAPIRouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "api_route.list_models",
				Credentials: apiRouteTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestAPIRouteUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newAPIRouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_route.other",
		Credentials: apiRouteTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
