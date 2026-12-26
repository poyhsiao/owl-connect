package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const scopusTestCredentials = `{"apiKey":"els-secret","values":{"institutionToken":"inst-secret"}}`

func newScopusTestExecutor(t *testing.T, handler http.HandlerFunc) *scopusExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewScopusExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestScopusActions(t *testing.T) {
	t.Parallel()

	executor := newScopusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-els-apikey") != "els-secret" || r.Header.Get("x-els-insttoken") != "inst-secret" {
			t.Errorf("headers = %v", r.Header)
		}
		w.Header().Set("x-ratelimit-limit", "100")
		w.Header().Set("x-ratelimit-remaining", "99")
		w.Header().Set("x-ratelimit-reset", "1700000000")
		switch r.URL.Path {
		case "/search/scopus", "/search/author", "/search/affiliation":
			_, _ = w.Write([]byte(`{"search-results":{"opensearch:totalResults":"1","opensearch:startIndex":"0","opensearch:itemsPerPage":"1","entry":[{"dc:title":"Paper"}]}}`))
		case "/serial/title":
			_, _ = w.Write([]byte(`{"serial-metadata-response":{"entry":[{"dc:title":"Journal"}]}}`))
		case "/abstract/DOI/10.1/x":
			_, _ = w.Write([]byte(`{"abstracts-retrieval-response":{"coredata":{"dc:title":"Paper"}}}`))
		case "/author/AUTHOR_ID/1":
			_, _ = w.Write([]byte(`{"author-retrieval-response":[{"coredata":{"dc:identifier":"1"}}]}`))
		case "/affiliation/AFFILIATION_ID/1":
			_, _ = w.Write([]byte(`{"affiliation-retrieval-response":{"affiliation-name":"Uni"}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"scopus.search_documents", map[string]any{"query": "TITLE(test)"}, "entries"},
		{"scopus.search_authors", map[string]any{"query": "AUTHLAST(Smith)"}, "entries"},
		{"scopus.search_affiliations", map[string]any{"query": "AFFIL(Stanford)"}, "entries"},
		{"scopus.search_sources", map[string]any{"title": "Nature"}, "entries"},
		{"scopus.get_abstract", map[string]any{"identifierType": "DOI", "identifier": "10.1/x"}, "record"},
		{"scopus.get_author", map[string]any{"identifierType": "AUTHOR_ID", "identifier": "1"}, "profiles"},
		{"scopus.get_affiliation", map[string]any{"identifierType": "AFFILIATION_ID", "identifier": "1"}, "profiles"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: scopusTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		object := out.(map[string]any)
		if object[tc.key] == nil || object["quota"] == nil {
			t.Fatalf("%s = %#v", tc.action, out)
		}
	}
}

func TestScopusValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newScopusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error-response":{"statusText":"bad els-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scopus.search_documents", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scopus.get_abstract", Credentials: scopusTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scopus.search_documents", Credentials: scopusTestCredentials,
		Input: map[string]any{"query": "x", "view": "COMPLETE", "count": 50},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scopus.search_documents", Credentials: scopusTestCredentials,
		Input: map[string]any{"query": "x"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "inst-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "scopus.unknown", Credentials: scopusTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
