package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func filloutTestExecutor(t *testing.T, handler http.HandlerFunc) *filloutExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFilloutExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func filloutExecute(executor *filloutExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFilloutExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  map[string]string
		body   map[string]any
		out    string
		key    string
	}{
		{"fillout.list_forms", nil, http.MethodGet, "/v1/api/forms", nil, nil, `{"forms":[{"id":"f1"}]}`, "forms"},
		{"fillout.get_form_metadata", map[string]any{"formId": "f/1"}, http.MethodGet, "/v1/api/forms/f%2F1", nil, nil, `{"id":"f/1"}`, "form"},
		{"fillout.list_submissions", map[string]any{"formId": "f1", "page": 2}, http.MethodGet, "/v1/api/forms/f1/submissions", map[string]string{"page": "2"}, nil, `{"responses":[{"id":"s1"}],"totalResponses":1,"pageCount":1}`, "submissions"},
		{"fillout.get_submission", map[string]any{"formId": "f1", "submissionId": "s1", "includeEditLink": true}, http.MethodGet, "/v1/api/forms/f1/submissions/s1", map[string]string{"includeEditLink": "true"}, nil, `{"submission":{"id":"s1"}}`, "submission"},
		{"fillout.create_submissions", map[string]any{"formId": "f1", "submissions": []any{map[string]any{"answers": map[string]any{"q": "a"}}}}, http.MethodPost, "/v1/api/forms/f1/submissions", nil, map[string]any{"submissions": []any{map[string]any{"answers": map[string]any{"q": "a"}}}}, `{"submissions":[{"id":"s2"}]}`, "submissions"},
		{"fillout.delete_submission", map[string]any{"formId": "f1", "submissionId": "s1"}, http.MethodDelete, "/v1/api/forms/f1/submissions/s1", nil, nil, `{"submissionId":"s1"}`, "deleted"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, auth string
			var query url.Values
			var body map[string]any
			executor := filloutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth, query = r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization"), r.URL.Query()
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.out))
			})

			out, err := filloutExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || auth != "Bearer secret" {
				t.Fatalf("request = %s %s auth=%q", method, path, auth)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			if tc.body != nil {
				if got, ok := body["submissions"]; !ok || got == nil {
					t.Fatalf("body = %#v", body)
				}
			}
			if _, ok := out.(map[string]any)[tc.key]; !ok {
				t.Fatalf("output missing %s: %#v", tc.key, out)
			}
		})
	}
}

func TestFilloutExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := filloutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"fillout.unknown", nil, contract.ErrActionNotFound.Code},
		{"fillout.get_form_metadata", nil, contract.ErrInvalidInput.Code},
		{"fillout.list_submissions", nil, contract.ErrInvalidInput.Code},
		{"fillout.get_submission", map[string]any{"formId": "f1"}, contract.ErrInvalidInput.Code},
		{"fillout.create_submissions", map[string]any{"formId": "f1"}, contract.ErrInvalidInput.Code},
		{"fillout.delete_submission", map[string]any{"formId": "f1"}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := filloutExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFilloutExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := filloutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := filloutExecute(executor, "fillout.list_forms", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := filloutExecute(executor, "fillout.list_forms", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := filloutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = filloutExecute(rateLimited, "fillout.list_forms", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
