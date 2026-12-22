package productivity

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

const getformTestCredentials = `{"apiKey":"test-key"}`

func newGetformTestExecutor(t *testing.T, handler http.HandlerFunc) *getformExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGetformExecutor()
	executor.client = server.Client()
	executor.submitURL, executor.apiURL = server.URL, server.URL

	return executor
}

func TestGetformSubmitForm(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotBody map[string]any
	executor := newGetformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		if r.Method != http.MethodPost || r.URL.Path != "/f/form-1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"success":true,"submission":{"hashId":"h1"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "getform.submit_form",
		Input: map[string]any{
			"formId": "form-1",
			"blocks": []any{
				map[string]any{"type": "sender", "properties": map[string]any{"email": "a@example.com"}},
				map[string]any{"type": "text", "name": "name", "value": "Ada"},
			},
		},
		Credentials: getformTestCredentials,
	})
	if err != nil {
		t.Fatalf("submit_form: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("x-api-key = %q", gotKey)
	}
	if blocks, ok := gotBody["blocks"].([]any); !ok || len(blocks) != 2 {
		t.Fatalf("body = %#v", gotBody)
	}
	if out.(map[string]any)["success"] != true {
		t.Fatalf("out = %#v", out)
	}
}

func TestGetformListSubmissions(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newGetformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/v1/forms/form-1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":{"id":"form-1","submissions":[],"pagination":{"count":0}}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "getform.list_submissions",
		Input: map[string]any{
			"formId": "form-1", "page": float64(2), "size": float64(10), "query": "ada",
			"files": false, "timezone": "Asia/Taipei",
		},
		Credentials: getformTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_submissions: %v", err)
	}
	for name, want := range map[string]string{
		"page": "2", "size": "10", "query": "ada", "files": "false", "timezone": "Asia/Taipei",
	} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
}

func TestGetformInputValidation(t *testing.T) {
	t.Parallel()

	executor := newGetformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing form id submit", map[string]any{"blocks": []any{}}},
		{"file block", map[string]any{"formId": "f", "blocks": []any{map[string]any{"type": "file"}}}},
		{"missing form id list", map[string]any{}},
		{"non-integer page", map[string]any{"formId": "f", "page": 1.5}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			action := "getform.submit_form"
			if _, ok := test.input["blocks"]; !ok {
				action = "getform.list_submissions"
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Input: test.input, Credentials: getformTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestGetformMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, body := range []string{``, `nope`} {
		executor := newGetformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getform.list_submissions", Input: map[string]any{"formId": "f"}, Credentials: getformTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	}
}

func TestGetformUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{}`, "provider_error", 502},
		{"forbidden", http.StatusForbidden, `{}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"error":"bad"}`, "provider_error", 400},
		{"not found", http.StatusNotFound, ``, "provider_error", 404},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
		{"payload success false", http.StatusOK, `{"success":false,"code":400,"message":"invalid"}`, "provider_error", 400},
		{"payload success false no code", http.StatusOK, `{"success":false}`, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newGetformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "getform.list_submissions", Input: map[string]any{"formId": "f"}, Credentials: getformTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestGetformCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newGetformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getform.list_submissions", Input: map[string]any{"formId": "f"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestGetformUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewGetformExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "getform.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
