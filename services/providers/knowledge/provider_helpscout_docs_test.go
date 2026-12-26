package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const helpscoutDocsTestCredentials = `{"apiKey":"hsd_secret"}`

func newHelpscoutDocsTestExecutor(t *testing.T, handler http.HandlerFunc) *helpscoutDocsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHelpscoutDocsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHelpscoutDocsActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newHelpscoutDocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Basic aHNkX3NlY3JldDpY" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.URL.Path == "/articles/a_1" {
			_, _ = io.WriteString(w, `{"article":{"id":1,"name":"Guide"}}`)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/collections/") && strings.HasSuffix(r.URL.Path, "/articles") {
			_, _ = io.WriteString(w, `{"articles":{"page":1,"pages":1,"count":1,"items":[{"id":1}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"sites":{"page":1,"pages":1,"count":1,"items":[{"id":1}]}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpscout_docs.list_sites", Credentials: helpscoutDocsTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["items"].([]any)) != 1 || out.(map[string]any)["count"] != float64(1) {
		t.Fatalf("list_sites = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpscout_docs.get_article", Credentials: helpscoutDocsTestCredentials,
		Input: map[string]any{"articleIdOrNumber": "a_1"},
	})
	if err != nil || out.(map[string]any)["article"].(map[string]any)["name"] != "Guide" {
		t.Fatalf("get_article = %#v, %v", out, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpscout_docs.list_articles", Credentials: helpscoutDocsTestCredentials,
		Input: map[string]any{"collectionId": "c 1"},
	})
	if err != nil {
		t.Fatalf("list_articles: %v", err)
	}
	if len(seen) != 3 || seen[0] != "GET /sites" || seen[1] != "GET /articles/a_1" ||
		seen[2] != "GET /collections/c%201/articles" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHelpscoutDocsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHelpscoutDocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad hsd_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpscout_docs.list_articles", Credentials: helpscoutDocsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "helpscout_docs.list_sites", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpscout_docs.list_sites", Credentials: helpscoutDocsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hsd_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpscout_docs.unknown", Credentials: helpscoutDocsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
