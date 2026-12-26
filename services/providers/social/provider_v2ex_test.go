package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const v2exTestCredentials = `{"apiKey":"v2ex-secret"}`

func newV2exTestExecutor(t *testing.T, handler http.HandlerFunc) *v2exExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewV2exExecutor()
	executor.client, executor.baseURL, executor.legacyBase = server.Client(), server.URL, server.URL
	return executor
}

func TestV2exActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, result, wantKey string
		input                                 map[string]any
		legacy                                bool
	}{
		{action: "v2ex.list_notifications", method: http.MethodGet, path: "/notifications", result: `[{"id":1}]`, wantKey: "notifications"},
		{action: "v2ex.delete_notification", method: http.MethodDelete, path: "/notifications/3", result: `null`, wantKey: "success",
			input: map[string]any{"notification_id": 3}},
		{action: "v2ex.list_hot_topics", method: http.MethodGet, path: "/topics/hot.json", result: `[{"id":1}]`, wantKey: "topics", legacy: true},
		{action: "v2ex.list_latest_topics", method: http.MethodGet, path: "/topics/latest.json", result: `[{"id":2}]`, wantKey: "topics", legacy: true},
		{action: "v2ex.get_current_member", method: http.MethodGet, path: "/member", result: `{"username":"ada"}`, wantKey: "member"},
		{action: "v2ex.get_current_token", method: http.MethodGet, path: "/token", result: `{"token":"t1"}`, wantKey: "token"},
		{action: "v2ex.create_token", method: http.MethodPost, path: "/tokens", result: `{"token":"t2"}`, wantKey: "token",
			input: map[string]any{"scope": "read", "expiration": 30}},
		{action: "v2ex.get_node", method: http.MethodGet, path: "/nodes/go", result: `{"name":"go"}`, wantKey: "node",
			input: map[string]any{"node_name": "go"}},
		{action: "v2ex.list_node_topics", method: http.MethodGet, path: "/nodes/go/topics", result: `[{"id":9}]`, wantKey: "topics",
			input: map[string]any{"node_name": "go"}},
		{action: "v2ex.get_topic", method: http.MethodGet, path: "/topics/9", result: `{"title":"hi"}`, wantKey: "topic",
			input: map[string]any{"topic_id": 9}},
		{action: "v2ex.list_topic_replies", method: http.MethodGet, path: "/topics/9/replies", result: `[{"id":11}]`, wantKey: "replies",
			input: map[string]any{"topic_id": 9}},
		{action: "v2ex.set_topic_sticky", method: http.MethodPost, path: "/topics/9/set-sticky", result: `{}`, wantKey: "success",
			input: map[string]any{"topic_id": 9, "duration": 3600}},
		{action: "v2ex.boost_topic", method: http.MethodPost, path: "/topics/9/boost", result: `{}`, wantKey: "success",
			input: map[string]any{"topic_id": 9}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newV2exTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if !tc.legacy && r.Header.Get("Authorization") != "Bearer v2ex-secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				if tc.legacy {
					_, _ = w.Write([]byte(tc.result))
					return
				}
				_, _ = w.Write([]byte(`{"success":true,"message":"2/50","result":` + tc.result + `}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: v2exTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
			if tc.action == "v2ex.list_notifications" && result["total"] != 50 {
				t.Fatalf("total = %#v", result["total"])
			}
		})
	}
}

func TestV2exValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newV2exTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid v2ex-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v2ex.get_current_member", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v2ex.get_topic", Credentials: v2exTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v2ex.unknown", Credentials: v2exTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v2ex.get_current_member", Credentials: v2exTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "v2ex-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newV2exTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "v2ex.get_current_member", Credentials: v2exTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
