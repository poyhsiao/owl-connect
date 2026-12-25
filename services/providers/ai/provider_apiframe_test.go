package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const apiframeTestCredentials = `{"apiKey":"afk_test"}`

func apiframeTestExecutor(t *testing.T, handler http.HandlerFunc) *apiframeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewApiframeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestApiframeGenerateAndJobActions(t *testing.T) {
	t.Parallel()

	var method, path string
	var query url.Values
	var headers http.Header
	var body map[string]any
	executor := apiframeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, headers = r.Method, r.URL.Path, r.URL.Query(), r.Header.Clone()
		body = nil
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch r.URL.Path {
		case "/v2/images/generate":
			_, _ = io.WriteString(w, `{"jobId":"11111111-1111-1111-1111-111111111111","status":"QUEUED"}`)
		case "/v2/models":
			_, _ = io.WriteString(w, `{"models":[{"id":"flux"}]}`)
		case "/v2/jobs/22222222-2222-2222-2222-222222222222":
			_, _ = io.WriteString(w, `{"id":"22222222-2222-2222-2222-222222222222","status":"COMPLETED","expired":false}`)
		case "/v2/jobs":
			_, _ = io.WriteString(w, `{"jobs":[],"nextCursor":null,"hasMore":false}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"missing"}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiframe.generate_image",
		Credentials: apiframeTestCredentials,
		Input: map[string]any{
			"body":           map[string]any{"model": "flux", "prompt": "a cat"},
			"idempotencyKey": "retry-1",
		},
	})
	if err != nil {
		t.Fatalf("generate_image: %v", err)
	}
	if method != http.MethodPost || path != "/v2/images/generate" {
		t.Fatalf("request = %s %s", method, path)
	}
	if got := headers.Get("X-API-Key"); got != "afk_test" {
		t.Fatalf("X-API-Key = %q", got)
	}
	if got := headers.Get("Idempotency-Key"); got != "retry-1" {
		t.Fatalf("Idempotency-Key = %q", got)
	}
	if body["model"] != "flux" || body["prompt"] != "a cat" {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["status"] != "QUEUED" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiframe.list_models",
		Credentials: apiframeTestCredentials,
		Input:       map[string]any{"modality": "image"},
	}); err != nil {
		t.Fatalf("list_models: %v", err)
	}
	if path != "/v2/models" || query.Get("modality") != "image" {
		t.Fatalf("list_models request = %s?%s", path, query.Encode())
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiframe.get_job",
		Credentials: apiframeTestCredentials,
		Input:       map[string]any{"id": "22222222-2222-2222-2222-222222222222"},
	}); err != nil {
		t.Fatalf("get_job: %v", err)
	}
	if path != "/v2/jobs/22222222-2222-2222-2222-222222222222" {
		t.Fatalf("get_job path = %s", path)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiframe.list_jobs",
		Credentials: apiframeTestCredentials,
		Input: map[string]any{
			"status":        "FAILED",
			"model":         "flux",
			"limit":         float64(25),
			"cursor":        "next",
			"scope":         "team",
			"search":        "33333333-3333-3333-3333-333333333333",
			"includeModels": true,
		},
	}); err != nil {
		t.Fatalf("list_jobs: %v", err)
	}
	for name, want := range map[string]string{
		"status":         "FAILED",
		"model":          "flux",
		"limit":          "25",
		"cursor":         "next",
		"scope":          "team",
		"search":         "33333333-3333-3333-3333-333333333333",
		"include_models": "true",
	} {
		if got := query.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
}

func TestApiframeInvalidInput(t *testing.T) {
	t.Parallel()

	executor := apiframeTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiframe.get_job",
		Credentials: apiframeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "apiframe.unknown",
		Credentials: apiframeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestApiframeUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		body       string
		wantCode   string
		wantStatus int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"non-JSON rate limited", http.StatusTooManyRequests, "Too Many Requests", "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"inactive key", http.StatusForbidden, `{"error":"API key is inactive"}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"error":"bad model"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"not found", http.StatusNotFound, `{"error":"missing job"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := apiframeTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "apiframe.list_models",
				Credentials: apiframeTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestApiframeCredentialAndIdentity(t *testing.T) {
	t.Parallel()

	executor := apiframeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/me" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("X-API-Key"); got != "afk_test" {
			t.Errorf("X-API-Key = %q", got)
		}
		_, _ = io.WriteString(w, `{"user":{"id":"user-1","email":"dev@example.com"},"team":{"id":"team-1","name":"Acme","plan":"pro"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "apiframe.list_models"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	identity, err := executor.QueryIdentity(context.Background(), apiframeTestCredentials)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if identity != "team-1" {
		t.Fatalf("identity = %q", identity)
	}

	rejected := apiframeTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"bad key"}`)
	})
	_, err = rejected.QueryIdentity(context.Background(), apiframeTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	limited := apiframeTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"slow down"}`)
	})
	_, err = limited.QueryIdentity(context.Background(), apiframeTestCredentials)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}
