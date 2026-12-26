package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const e2bCredentials = `{"apiKey":"e2b-secret"}`

func newE2bTestExecutor(t *testing.T, handler http.HandlerFunc) *E2bExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &E2bExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestE2bActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   string
		body    string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name: "create sandbox", action: "e2b.create_sandbox",
			input:  map[string]any{"templateID": "tpl1", "timeout": 60, "secure": true},
			method: http.MethodPost, path: "/sandboxes",
			body:    `{"secure":true,"templateID":"tpl1","timeout":60}`,
			payload: `{"sandboxID":"s1"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["sandbox"].(map[string]any)["sandboxID"] != "s1" {
					t.Fatalf("sandbox = %#v", out["sandbox"])
				}
			},
		},
		{
			name: "list sandboxes", action: "e2b.list_sandboxes",
			input:  map[string]any{"state": []any{"running"}, "limit": 10},
			method: http.MethodGet, path: "/v2/sandboxes", query: "limit=10&state=running",
			payload: `[{"sandboxID":"s1","state":"running"}]`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["sandboxes"].([]any)) != 1 {
					t.Fatalf("sandboxes = %#v", out["sandboxes"])
				}
			},
		},
		{
			name: "get sandbox", action: "e2b.get_sandbox", input: map[string]any{"sandboxID": "s/1"},
			method: http.MethodGet, path: "/sandboxes/s%2F1", payload: `{"sandboxID":"s/1"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["sandbox"].(map[string]any)["sandboxID"] != "s/1" {
					t.Fatalf("sandbox = %#v", out["sandbox"])
				}
			},
		},
		{
			name: "delete sandbox", action: "e2b.delete_sandbox", input: map[string]any{"sandboxID": "s1"},
			method: http.MethodDelete, path: "/sandboxes/s1", payload: ``,
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true || out["sandboxID"] != "s1" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newE2bTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("x-api-key") != "e2b-secret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
				}
				if tc.body != "" {
					var got, want any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Errorf("decode: %v", err)
					}
					if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
						t.Fatal(err)
					}
					gotJSON, _ := json.Marshal(got)
					wantJSON, _ := json.Marshal(want)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.payload == "" {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: e2bCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestE2bValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newE2bTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow e2b-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"e2b.create_sandbox", nil},
		{"e2b.get_sandbox", nil},
		{"e2b.delete_sandbox", nil},
		{"e2b.create_sandbox", map[string]any{"templateID": "t1", "timeout": "60"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: e2bCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "e2b.list_sandboxes", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "e2b.list_sandboxes", Credentials: e2bCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "e2b-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad e2b-secret"}`))
	})
	errorExecutor := &E2bExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "e2b.list_sandboxes", Credentials: e2bCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "e2b-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "e2b.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
