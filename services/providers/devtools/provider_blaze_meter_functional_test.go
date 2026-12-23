package devtools

import (
	"io"
	"net/http"
	"testing"

	"app/services/providers/providertest"
)

func newBlazeMeterFunctionalTestExecutor(t *testing.T, handler http.HandlerFunc) *blazeMeterFunctionalExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBlazeMeterFunctionalExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBlazeMeterFunctionalActions(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		input map[string]any
		path  string
		query string
	}{
		{"list_multi_tests", map[string]any{"workspaceId": float64(12), "projectId": float64(3), "skip": float64(5), "limit": float64(10), "sort": []any{"name", "-created"}}, "/multi-tests", "limit=10&projectId=3&skip=5&sort=name&sort=-created&workspaceId=12"},
		{"get_multi_test", map[string]any{"collectionId": float64(0), "populateTests": true}, "/multi-tests/0", "populateTests=true"},
		{"get_active_sessions", nil, "/user/active-sessions", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBlazeMeterFunctionalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, test.path)
				}
				if r.URL.RawQuery != test.query {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, test.query)
				}
				if authorization := r.Header.Get("authorization"); authorization != blazeMeterTestAuthorization {
					t.Errorf("authorization = %q", authorization)
				}
				_, _ = io.WriteString(w, `{"api_version":4,"request_id":"req-1","result":{"id":1}}`)
			})

			out, err := blazeMeterExecute(executor, "blaze_meter_functional."+test.name, test.input, blazeMeterTestCredentials)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload["apiVersion"] != int64(4) || payload["requestId"] != "req-1" {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestBlazeMeterFunctionalInvalidInput(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterFunctionalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"list_multi_tests", map[string]any{}},
		{"list_multi_tests", map[string]any{"workspaceId": float64(0)}},
		{"list_multi_tests", map[string]any{"workspaceId": float64(1), "sort": []any{float64(1)}}},
		{"get_multi_test", map[string]any{}},
		{"get_multi_test", map[string]any{"collectionId": float64(-1)}},
		{"get_multi_test", map[string]any{"collectionId": float64(1), "populateTests": "yes"}},
	} {
		_, err := blazeMeterExecute(executor, "blaze_meter_functional."+test.action, test.input, blazeMeterTestCredentials)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBlazeMeterFunctionalUpstreamError(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterFunctionalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"error":{"message":"upstream exploded"}}`)
	})

	_, err := blazeMeterExecute(executor, "blaze_meter_functional.get_active_sessions", nil, blazeMeterTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBlazeMeterFunctionalCredentialError(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterFunctionalTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{"apiKey":"secret"}`, `{"apiKeyId":"key-id"}`} {
		_, err := blazeMeterExecute(executor, "blaze_meter_functional.get_active_sessions", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
