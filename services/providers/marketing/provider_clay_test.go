package marketing

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

type clayRoundTripFunc func(*http.Request) (*http.Response, error)

func (f clayRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func clayTestExecutor(t *testing.T, handler http.HandlerFunc) *clayExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewClayExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func clayExecute(ctx context.Context, executor *clayExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestClayExecutorIdentityAndSearch(t *testing.T) {
	t.Parallel()
	var lastPath, lastMethod, lastKey string
	var lastBody []byte
	executor := clayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastMethod, lastKey = r.URL.Path, r.Method, r.Header.Get("clay-api-key")
		lastBody, _ = io.ReadAll(r.Body)
		if r.URL.Path == "/me" {
			_, _ = io.WriteString(w, `{"user":{"id":"u1","name":"Ann"},"workspace":{"id":"w1","name":"Acme"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"search_id":"s1","source_type":"people"}`)
	})

	out, err := clayExecute(marketingPrivateTestContext(), executor, "clay.get_me", nil, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/me" || lastKey != "secret" {
		t.Fatalf("request = %s %s %q", lastMethod, lastPath, lastKey)
	}
	if out.(map[string]any)["workspace"].(map[string]any)["id"] != "w1" {
		t.Fatalf("output = %#v", out)
	}

	_, err = clayExecute(marketingPrivateTestContext(), executor, "clay.create_search", map[string]any{"query": "industry: saas"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/search/query-mode" || string(lastBody) != `{"query":"industry: saas"}` {
		t.Fatalf("request = %s %s %s", lastMethod, lastPath, lastBody)
	}
}

func TestClayExecutorRoutinePaths(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastBody []byte
	executor := clayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		lastBody, _ = io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/routines/function:t1/run":
		case "/routines/run/r1/results":
			if r.URL.Query().Get("cursor") != "c1" || r.URL.Query().Get("limit") != "10" {
				t.Errorf("query = %v", r.URL.Query())
			}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"routine_run_id":"r1","status":"in_progress"}`)
	})

	_, err := clayExecute(marketingPrivateTestContext(), executor, "clay.run_routine", map[string]any{
		"routine_id": "function:t1",
		"items":      []any{map[string]any{"id": "i1", "inputs": map[string]any{"email": "a@b.co"}}},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/routines/function:t1/run" {
		t.Fatalf("path = %s", lastPath)
	}
	if string(lastBody) != `{"items":[{"id":"i1","inputs":{"email":"a@b.co"}}]}` {
		t.Fatalf("body = %s", lastBody)
	}

	_, err = clayExecute(marketingPrivateTestContext(), executor, "clay.get_routine_results", map[string]any{
		"routine_run_id": "r1", "cursor": "c1", "limit": float64(10),
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/routines/run/r1/results" {
		t.Fatalf("path = %s", lastPath)
	}
}

func TestClayExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := clayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"clay.get_search_results", map[string]any{}},
		{"clay.run_routine", map[string]any{}},
		{"clay.get_routine_results", map[string]any{}},
		{"clay.get_routine_batch_results", map[string]any{}},
		{"clay.get_routine_results", map[string]any{"routine_run_id": ".."}},
		{"clay.run_routine_batch", map[string]any{"routine_id": "r1", "fileUrl": "https://example.com/input.jsonl"}},
	} {
		_, err := clayExecute(marketingPrivateTestContext(), executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := clayExecute(marketingPrivateTestContext(), executor, "clay.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestClayExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"server error", http.StatusInternalServerError, `{}`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{}`, "rate_limited"},
		{"invalid json", http.StatusOK, `not json`, "provider_error"},
		{"empty body", http.StatusOK, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := clayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := clayExecute(marketingPrivateTestContext(), executor, "clay.get_credit_balance", nil, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestClayExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := clayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := clayExecute(marketingPrivateTestContext(), executor, "clay.get_me", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestClayExecutorRunRoutineBatch(t *testing.T) {
	t.Parallel()
	const batch = "{\"id\":\"i1\",\"inputs\":{}}\n"
	var uploaded []byte
	var uploadMime string
	var putBody []byte
	executor := clayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/input.jsonl":
			_, _ = io.WriteString(w, batch)
		case r.URL.Path == "/routines/r1/run-batch/upload-url":
			_, _ = io.WriteString(w, `{"upload_url":"http://`+r.Host+`/upload","file_id":"f1"}`)
		case r.URL.Path == "/upload":
			if r.Method != http.MethodPut || r.Header.Get("Content-Type") != "application/x-ndjson" {
				t.Errorf("upload = %s %s", r.Method, r.Header.Get("Content-Type"))
			}
			putBody, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/routines/r1/run-batch/start":
			body, _ := io.ReadAll(r.Body)
			if string(body) != `{"file_id":"f1","webhook_id":"w1"}` {
				t.Errorf("start body = %s", body)
			}
			_, _ = io.WriteString(w, `{"routine_run_id":"b1","status":"in_progress"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	executor.upload = func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		uploaded, uploadMime = body, mimeType
		if filename != "input.jsonl" {
			t.Errorf("filename = %s", filename)
		}
		return &models.FileRecord{ID: 1}, nil
	}

	out, err := clayExecute(marketingPrivateTestContext(), executor, "clay.run_routine_batch", map[string]any{
		"routine_id": "r1",
		"fileUrl":    executor.baseURL + "/input.jsonl",
		"webhook_id": "w1",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if string(uploaded) != batch || uploadMime != "application/x-ndjson" || string(putBody) != batch {
		t.Fatalf("uploaded = %q mime = %q put = %q", uploaded, uploadMime, putBody)
	}
	if out.(map[string]any)["routine_run_id"] != "b1" {
		t.Fatalf("output = %#v", out)
	}
}

func TestClayExecutorRunRoutineBatchWebhookValidation(t *testing.T) {
	t.Parallel()
	executor := clayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call %s", r.URL.Path)
	})
	executor.upload = func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		t.Error("unexpected transit upload")
		return nil, nil
	}

	for _, webhookID := range []any{"", strings.Repeat("w", 65), float64(123), nil} {
		_, err := clayExecute(marketingPrivateTestContext(), executor, "clay.run_routine_batch", map[string]any{
			"routine_id": "r1",
			"fileUrl":    "https://93.184.216.34/input.jsonl",
			"webhook_id": webhookID,
		}, `{"apiKey":"secret"}`)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestClayExecutorRejectsPrivateUploadTarget(t *testing.T) {
	t.Parallel()
	const batch = "{\"id\":\"i1\",\"inputs\":{}}\n"
	var putReached bool
	executor := clayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/routines/r1/run-batch/upload-url":
			_, _ = io.WriteString(w, `{"upload_url":"https://localhost/upload","file_id":"f1"}`)
		case "/upload":
			putReached = true
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	transport := executor.client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	executor.client.Transport = clayRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Host {
		case "93.184.216.34":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(batch)),
				Request:    request,
			}, nil
		default:
			return transport.RoundTrip(request)
		}
	})
	executor.upload = func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 1}, nil
	}

	_, err := clayExecute(contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: false}), executor, "clay.run_routine_batch", map[string]any{
		"routine_id": "r1",
		"fileUrl":    "https://93.184.216.34/input.jsonl",
	}, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "public address") {
		t.Fatalf("error = %v, want private upload target rejection", err)
	}
	if putReached {
		t.Fatal("private upload target was requested")
	}
}

func TestClayRedirectClientRechecksTargets(t *testing.T) {
	t.Parallel()

	executor := NewClayExecutor(nil)
	blocked := context.Background()
	private := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/internal", nil)
	if err := executor.redirectClient(blocked).CheckRedirect(private, nil); err == nil {
		t.Fatal("redirect to private address was allowed")
	}
	public := httptest.NewRequest(http.MethodGet, "http://93.184.216.34/file", nil)
	if err := executor.redirectClient(blocked).CheckRedirect(public, nil); err != nil {
		t.Fatalf("redirect to public address failed: %v", err)
	}
	if err := executor.uploadRedirectClient(blocked).CheckRedirect(public, nil); err == nil {
		t.Fatal("non-HTTPS upload redirect was allowed")
	}
	secure := httptest.NewRequest(http.MethodPut, "https://93.184.216.34/upload", nil)
	if err := executor.uploadRedirectClient(blocked).CheckRedirect(secure, nil); err != nil {
		t.Fatalf("HTTPS upload redirect failed: %v", err)
	}
	allowed := marketingPrivateTestContext()
	if err := executor.redirectClient(allowed).CheckRedirect(private, nil); err != nil {
		t.Fatalf("private network redirect should be allowed: %v", err)
	}
	if err := executor.uploadRedirectClient(allowed).CheckRedirect(public, nil); err != nil {
		t.Fatalf("private network upload redirect should be allowed: %v", err)
	}
}

func TestClayProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	_, err := NewClayProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/me", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
