package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const contentfulGraphqlTestCredentials = `{"apiKey":"cf-graphql-secret","spaceId":"sp1","environmentId":"master","region":"global"}`

func newContentfulGraphqlTestExecutor(t *testing.T, handler http.HandlerFunc) *contentfulGraphqlExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewContentfulGraphqlExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestContentfulGraphqlExecuteQuery(t *testing.T) {
	t.Parallel()

	executor := newContentfulGraphqlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/content/v1/spaces/sp1/environments/master" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer cf-graphql-secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"query":"{ __typename }"`) || !strings.Contains(string(body), `"variables"`) {
			t.Errorf("body = %s", body)
		}
		w.Header().Set("x-contentful-request-id", "req-1")
		w.Header().Set("x-contentful-graphql-query-cost", "10")
		_, _ = io.WriteString(w, `{"data":{"__typename":"Query"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "contentful_graphql.execute_query",
		Input:       map[string]any{"query": "{ __typename }", "variables": map[string]any{"limit": float64(5)}},
		Credentials: contentfulGraphqlTestCredentials,
	})
	if err != nil {
		t.Fatalf("execute_query: %v", err)
	}
	payload := out.(map[string]any)
	if payload["data"].(map[string]any)["__typename"] != "Query" || payload["requestId"] != "req-1" || payload["queryCost"] != 10 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestContentfulGraphqlValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newContentfulGraphqlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"cf-graphql-secret failed"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"contentful_graphql.execute_query", nil, contentfulGraphqlTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentful_graphql.execute_query", map[string]any{"query": "{ __typename }", "variables": "bad"}, contentfulGraphqlTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentful_graphql.execute_query", map[string]any{"query": "{ __typename }", "region": "ap"}, contentfulGraphqlTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentful_graphql.execute_query", map[string]any{"query": "{ __typename }"}, `{"apiKey":"cf-graphql-secret"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"contentful_graphql.execute_query", map[string]any{"query": "{ __typename }"}, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "contentful_graphql.execute_query", Input: map[string]any{"query": "{ __typename }"}, Credentials: contentfulGraphqlTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "cf-graphql-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
