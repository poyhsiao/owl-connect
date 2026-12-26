package ai

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const deepgramTestCredentials = `{"apiKey":"dg-secret"}`

func newDeepgramTestExecutor(t *testing.T, handler http.HandlerFunc) *deepgramExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDeepgramExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDeepgramActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path string
		input        map[string]any
		wantQuery    map[string]string
		response     string
		wantField    string
	}{
		{"deepgram.list_projects", "/projects", nil, nil, `{"projects":[{"project_id":"p1","name":"Main"}]}`, "projects"},
		{"deepgram.get_project", "/projects/p1", map[string]any{"projectId": "p1"}, nil, `{"project_id":"p1","name":"Main","mip_opt_out":false}`, "project"},
		{"deepgram.list_project_keys", "/projects/p1/keys", map[string]any{"projectId": "p1", "status": "active"}, map[string]string{"status": "active"}, `{"api_keys":[{"member":{"member_id":"m1"},"api_key":{"api_key_id":"k1","scopes":["read"]}}]}`, "apiKeys"},
		{"deepgram.list_project_balances", "/projects/p1/balances", map[string]any{"projectId": "p1"}, nil, `{"balances":[{"balance_id":"b1","amount":10,"units":"USD"}]}`, "balances"},
		{"deepgram.list_models", "/models", map[string]any{"includeOutdated": true}, map[string]string{"include_outdated": "true"}, `{"stt":[{"name":"nova","languages":["en"]}],"tts":[]}`, "stt"},
		{"deepgram.get_model", "/models/nova", map[string]any{"modelId": "nova"}, nil, `{"name":"nova","canonical_name":"nova-2"}`, "model"},
		{"deepgram.list_project_models", "/projects/p1/models", map[string]any{"projectId": "p1"}, nil, `{"stt":[{"name":"nova"}],"tts":[]}`, "stt"},
		{"deepgram.get_project_model", "/projects/p1/models/nova", map[string]any{"projectId": "p1", "modelId": "nova"}, nil, `{"name":"nova"}`, "model"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotAuth string
			var gotQuery url.Values
			executor := newDeepgramTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: deepgramTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotAuth != "Token dg-secret" {
				t.Errorf("request = %s auth=%q", gotPath, gotAuth)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestDeepgramErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newDeepgramTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"err_msg":"denied dg-secret"}`)
	})

	for _, action := range []string{"deepgram.get_project", "deepgram.list_project_keys", "deepgram.get_model", "deepgram.get_project_model"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: deepgramTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deepgram.list_projects", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deepgram.unknown", Credentials: deepgramTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "deepgram.list_projects", Credentials: deepgramTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "dg-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
