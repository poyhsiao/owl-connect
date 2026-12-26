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

func feedierTestExecutor(t *testing.T, handler http.HandlerFunc) *feedierExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFeedierExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func feedierExecute(executor *feedierExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFeedierExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action       string
		input        map[string]any
		method       string
		path         string
		query        map[string]string
		form         map[string]string
		body         map[string]any
		responseBody string
	}{
		{"feedier.list_reports", map[string]any{"page": 2, "name": "Weekly", "user_id": 3}, http.MethodGet, "/v3/reports", map[string]string{"page": "2", "filter[name]": "Weekly", "filter[user_id]": "3"}, nil, nil, `{"data":[{"id":1}],"links":{},"meta":{}}`},
		{"feedier.create_report", map[string]any{"name": "Weekly", "user_id": 3, "team_id": 4, "format": "pdf"}, http.MethodPost, "/v3/reports", nil, map[string]string{"name": "Weekly", "user_id": "3", "team_id": "4", "format": "pdf"}, nil, `{"id":7}`},
		{"feedier.get_report", map[string]any{"report_id": 7}, http.MethodGet, "/v3/reports/7", nil, nil, nil, `{"id":7}`},
		{"feedier.update_report", map[string]any{"report_id": 7, "name": "Daily"}, http.MethodPut, "/v3/reports/7", nil, map[string]string{"name": "Daily"}, nil, `{"id":7,"name":"Daily"}`},
		{"feedier.delete_report", map[string]any{"report_id": 7}, http.MethodDelete, "/v3/reports/7", nil, nil, nil, ``},
		{"feedier.create_report_share_link", map[string]any{"report_id": 7, "expiration": "2025-01-01"}, http.MethodPost, "/v3/reports/7/share", nil, nil, map[string]any{"expiration": "2025-01-01"}, `{"url":"https://share"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, auth string
			var query, form url.Values
			var body map[string]any
			executor := feedierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth, query = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				if len(tc.form) > 0 {
					if err := r.ParseForm(); err != nil {
						t.Errorf("parse form: %v", err)
					}
					form = r.PostForm
				}
				if tc.body != nil {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.responseBody))
			})

			out, err := feedierExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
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
			for key, want := range tc.form {
				if got := form.Get(key); got != want {
					t.Fatalf("form %s = %q, want %q", key, got, want)
				}
			}
			for key, want := range tc.body {
				if got, ok := body[key]; !ok || got != want {
					t.Fatalf("body %s = %#v, want %#v", key, got, want)
				}
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFeedierExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := feedierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"feedier.unknown", nil, contract.ErrActionNotFound.Code},
		{"feedier.get_report", nil, contract.ErrInvalidInput.Code},
		{"feedier.get_report", map[string]any{"report_id": "7"}, contract.ErrInvalidInput.Code},
		{"feedier.update_report", nil, contract.ErrInvalidInput.Code},
		{"feedier.delete_report", nil, contract.ErrInvalidInput.Code},
		{"feedier.create_report_share_link", nil, contract.ErrInvalidInput.Code},
		{"feedier.list_reports", map[string]any{"page": "2"}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := feedierExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFeedierExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := feedierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := feedierExecute(executor, "feedier.list_reports", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := feedierExecute(executor, "feedier.list_reports", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := feedierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = feedierExecute(rateLimited, "feedier.list_reports", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
