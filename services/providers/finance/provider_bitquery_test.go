package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bitqueryTestCredentials = `{"apiKey":"secret"}`

func newBitqueryTestExecutor(t *testing.T, handler http.HandlerFunc) *BitqueryExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &BitqueryExecutor{Client: server.Client(), BaseURL: server.URL + "/graphql"}
}

func TestBitqueryRunQuery(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newBitqueryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"data":{"EVM":{"Blocks":[]}}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bitquery.run_query",
		Credentials: bitqueryTestCredentials,
		Input: map[string]any{
			"query":         "query Blocks { EVM { Blocks { Block { Number } } } }",
			"variables":     map[string]any{"network": "eth"},
			"operationName": "Blocks",
		},
	})
	if err != nil {
		t.Fatalf("run_query: %v", err)
	}

	if body["query"] != "query Blocks { EVM { Blocks { Block { Number } } } }" {
		t.Fatalf("query = %#v", body["query"])
	}
	if variables, ok := body["variables"].(map[string]any); !ok || variables["network"] != "eth" {
		t.Fatalf("variables = %#v", body["variables"])
	}
	if body["operationName"] != "Blocks" {
		t.Fatalf("operationName = %#v", body["operationName"])
	}

	envelope := out.(map[string]any)
	if _, ok := envelope["data"].(map[string]any); !ok {
		t.Fatalf("output = %#v", envelope)
	}
}

func TestBitqueryOmitsAbsentFields(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newBitqueryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"errors":[{"message":"bad"}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bitquery.run_query",
		Credentials: bitqueryTestCredentials,
		Input:       map[string]any{"query": "{ EVM { Blocks { Block { Number } } } }"},
	})
	if err != nil {
		t.Fatalf("run_query: %v", err)
	}

	if _, ok := body["variables"]; ok {
		t.Fatalf("variables sent = %#v", body["variables"])
	}
	if _, ok := body["operationName"]; ok {
		t.Fatalf("operationName sent = %#v", body["operationName"])
	}
	if _, ok := out.(map[string]any)["errors"]; !ok {
		t.Fatalf("output = %#v", out)
	}
}

func TestBitqueryInputValidation(t *testing.T) {
	t.Parallel()

	executor := newBitqueryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name  string
		input map[string]any
	}{
		{name: "missing query", input: map[string]any{}},
		{name: "blank query", input: map[string]any{"query": "  "}},
		{name: "variables not object", input: map[string]any{"query": "{ x }", "variables": []any{1}}},
		{name: "blank operation name", input: map[string]any{"query": "{ x }", "operationName": " "}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "bitquery.run_query",
				Credentials: bitqueryTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBitqueryCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBitqueryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "   ", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "bitquery.run_query",
			Credentials: credentials,
			Input:       map[string]any{"query": "{ x }"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBitqueryUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"errors":[{"message":"slow down"}]}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"message":"bad key"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: ``, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusBadRequest, body: `{"errors":[{"message":"bad query"}]}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newBitqueryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "bitquery.run_query",
				Credentials: bitqueryTestCredentials,
				Input:       map[string]any{"query": "{ x }"},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestBitqueryInvalidResponses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		body string
	}{
		{name: "invalid json", body: `not json`},
		{name: "non object", body: `[1,2]`},
		{name: "invalid envelope", body: `{"foo":"bar"}`},
		{name: "empty body", body: ``},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newBitqueryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "bitquery.run_query",
				Credentials: bitqueryTestCredentials,
				Input:       map[string]any{"query": "{ x }"},
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestBitqueryUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newBitqueryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bitquery.other"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
