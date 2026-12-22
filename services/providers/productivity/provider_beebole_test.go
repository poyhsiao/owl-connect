package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const beeboleTestCredentials = `{"apiKey":"test-key"}`

func newBeeboleTestExecutor(t *testing.T, handler http.HandlerFunc) *beeboleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBeeboleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBeeboleExecuteGraphql(t *testing.T) {
	t.Parallel()

	var gotKey, gotAccept, gotContentType string
	var gotBody map[string]any
	executor := newBeeboleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("apikey")
		gotAccept = r.Header.Get("accept")
		gotContentType = r.Header.Get("content-type")
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"data":{"viewer":{"name":"Ada"}},"extensions":{"cost":1}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "beebole.execute_graphql",
		Input: map[string]any{
			"query":         "query Viewer { viewer { name } }",
			"variables":     map[string]any{"first": float64(1)},
			"operationName": "Viewer",
		},
		Credentials: beeboleTestCredentials,
	})
	if err != nil {
		t.Fatalf("execute_graphql: %v", err)
	}
	if gotKey != "test-key" || gotAccept != "application/json" || gotContentType != "application/json" {
		t.Fatalf("headers = key %q, accept %q, content-type %q", gotKey, gotAccept, gotContentType)
	}
	if gotBody["query"] != "query Viewer { viewer { name } }" || gotBody["operationName"] != "Viewer" {
		t.Fatalf("body = %#v", gotBody)
	}
	if variables, ok := gotBody["variables"].(map[string]any); !ok || variables["first"] != float64(1) {
		t.Fatalf("variables = %#v", gotBody["variables"])
	}
	payload, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if _, ok := payload["data"].(map[string]any); !ok {
		t.Fatalf("data = %#v", payload["data"])
	}
	if extensions, ok := payload["extensions"].(map[string]any); !ok || extensions["cost"] != float64(1) {
		t.Fatalf("extensions = %#v", payload["extensions"])
	}
	if _, ok := payload["errors"]; ok {
		t.Fatalf("errors should be omitted: %#v", payload)
	}
}

func TestBeeboleInputValidation(t *testing.T) {
	t.Parallel()

	executor := newBeeboleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing query", map[string]any{}},
		{"blank query", map[string]any{"query": "  "}},
		{"non-string query", map[string]any{"query": float64(1)}},
		{"variables not object", map[string]any{"query": "{}", "variables": "x"}},
		{"blank operation name", map[string]any{"query": "{}", "operationName": ""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "beebole.execute_graphql",
				Input:       test.input,
				Credentials: beeboleTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBeeboleCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBeeboleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "  ", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "beebole.execute_graphql",
			Input:       map[string]any{"query": "{}"},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBeeboleUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		status  int
		body    string
		code    string
		want    int
		message string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", 429, "slow down"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", 502, "bad key"},
		{"forbidden", http.StatusForbidden, ``, "provider_error", 502, "Provider request failed with HTTP 403."},
		{"bad request", http.StatusBadRequest, `{"errors":[{"message":"syntax error"}]}`, "provider_error", 400, "syntax error"},
		{"server error", http.StatusInternalServerError, `oops`, "provider_error", 502, "oops"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBeeboleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "beebole.execute_graphql",
				Input:       map[string]any{"query": "{}"},
				Credentials: beeboleTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			if err.Error() != test.message {
				t.Fatalf("message = %q, want %q", err.Error(), test.message)
			}
		})
	}
}

func TestBeeboleMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"non-object payload", `[]`},
		{"errors not array", `{"errors":{}}`},
		{"error entry not object", `{"errors":["nope"]}`},
		{"error message not string", `{"errors":[{"message":1}]}`},
		{"locations not array", `{"errors":[{"locations":{}}]}`},
		{"location not object", `{"errors":[{"locations":[1]}]}`},
		{"location line not integer", `{"errors":[{"locations":[{"line":1.5}]}]}`},
		{"path not array", `{"errors":[{"path":"x"}]}`},
		{"extensions not object", `{"extensions":[]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBeeboleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "beebole.execute_graphql",
				Input:       map[string]any{"query": "{}"},
				Credentials: beeboleTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestBeeboleUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBeeboleExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "beebole.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
