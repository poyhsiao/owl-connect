package ai

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wejamAITestCredentials = `{"apiKey":"test-key"}`

func newWejamAITestExecutor(t *testing.T, handler http.HandlerFunc) *wejamAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWejamAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestWejamAIExportData(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotQuery url.Values
	executor := newWejamAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery = r.Header.Get("x-api-key"), r.URL.Query()
		if r.URL.Path != "/api/v1/data-exports/users" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":[{"email":"a@example.com"}],"meta":{"total":1,"page":2,"limit":5,"hasNext":false}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "wejam_ai.export_data",
		Input:       map[string]any{"resource": "users", "page": float64(2), "limit": float64(5)},
		Credentials: wejamAITestCredentials,
	})
	if err != nil {
		t.Fatalf("export_data: %v", err)
	}
	if gotKey != "test-key" || gotQuery.Get("page") != "2" || gotQuery.Get("limit") != "5" {
		t.Fatalf("key = %q, query = %#v", gotKey, gotQuery)
	}
	payload := out.(map[string]any)
	if payload["resource"] != "users" {
		t.Fatalf("resource = %#v", payload["resource"])
	}
	meta := payload["meta"].(map[string]any)
	if meta["total"] != float64(1) || meta["hasNext"] != false {
		t.Fatalf("meta = %#v", meta)
	}
	if data := payload["data"].([]any); len(data) != 1 {
		t.Fatalf("data = %#v", data)
	}
}

func TestWejamAIInputValidation(t *testing.T) {
	t.Parallel()

	executor := newWejamAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing resource", map[string]any{}},
		{"unsupported resource", map[string]any{"resource": "aliens"}},
		{"non-string resource", map[string]any{"resource": float64(1)}},
		{"non-integer page", map[string]any{"resource": "users", "page": 1.5}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "wejam_ai.export_data", Input: test.input, Credentials: wejamAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestWejamAIMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"invalid json", `nope`},
		{"empty body", ``},
		{"no meta", `{"data":[]}`},
		{"meta not object", `{"data":[],"meta":[]}`},
		{"data not array", `{"data":{},"meta":{"total":1,"page":1,"limit":1,"hasNext":false}}`},
		{"data item not object", `{"data":[1],"meta":{"total":1,"page":1,"limit":1,"hasNext":false}}`},
		{"meta total not number", `{"data":[],"meta":{"page":1,"limit":1,"hasNext":false}}`},
		{"meta hasNext not bool", `{"data":[],"meta":{"total":1,"page":1,"limit":1,"hasNext":"no"}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newWejamAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "wejam_ai.export_data", Input: map[string]any{"resource": "users"}, Credentials: wejamAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestWejamAIUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, `{"detail":"bad key"}`, "provider_error", 502},
		{"not found", http.StatusNotFound, `{"message":["a","b"]}`, "provider_error", 404},
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited", 429},
		{"bad request", http.StatusBadRequest, `plain`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newWejamAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "wejam_ai.export_data", Input: map[string]any{"resource": "users"}, Credentials: wejamAITestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestWejamAICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newWejamAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wejam_ai.export_data", Input: map[string]any{"resource": "users"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestWejamAIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewWejamAIExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wejam_ai.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
