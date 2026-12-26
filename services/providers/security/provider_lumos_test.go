package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func lumosTestExecutor(t *testing.T, handler http.HandlerFunc) *lumosExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLumosExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLumosExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := lumosTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if strings.HasPrefix(r.URL.Path, "/appstore/apps/") || strings.HasPrefix(r.URL.Path, "/appstore/access_requests/") {
			_, _ = io.WriteString(w, `{"id":"1","name":"Demo"}`)
			return
		}
		_, _ = io.WriteString(w, `{"items":[{"id":"1"}],"page":1,"size":50,"total":1}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"lumos.list_appstore_apps", map[string]any{"name_search": "Slack", "exact_match": true}},
		{"lumos.get_appstore_app", map[string]any{"app_id": "app 1", "expand": []any{"owner"}}},
		{"lumos.list_access_requests", map[string]any{"statuses": []any{"pending"}, "sort": "ASC"}},
		{"lumos.get_access_request", map[string]any{"id": "req 1"}},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any); !ok {
			t.Fatalf("%s output = %#v", test.action, out)
		}
	}
	want := "GET /appstore/apps?exact_match=true&name_search=Slack&page=1&size=50,GET /appstore/apps/app%201?expand=owner,GET /appstore/access_requests?page=1&size=50&sort=ASC&statuses=pending,GET /appstore/access_requests/req%201"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v", calls)
	}
}

func TestLumosExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := lumosTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "lumos.list_appstore_apps", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"lumos.get_appstore_app", nil, "invalid_input"},
		{"lumos.get_access_request", nil, "invalid_input"},
		{"lumos.list_access_requests", map[string]any{"sort": "INVALID"}, "invalid_input"},
		{"lumos.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = lumosTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"detail":"rate limit secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lumos.list_appstore_apps", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
