package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const algoliaTestCredentials = `{"apiKey":"test-key","applicationId":"APP1"}`

func newAlgoliaTestExecutor(t *testing.T, handler http.HandlerFunc) *algoliaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAlgoliaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAlgoliaSearchIndex(t *testing.T) {
	t.Parallel()

	var method, path, applicationID, apiKey string
	var body map[string]any
	executor := newAlgoliaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		applicationID, apiKey = r.Header.Get("x-algolia-application-id"), r.Header.Get("x-algolia-api-key")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"hits":[{"objectID":"1"}],"nbHits":1,"page":0}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "algolia.search_index",
		Input: map[string]any{
			"indexName":   "products",
			"query":       "shoe",
			"hitsPerPage": float64(5),
			"facets":      []any{"brand", "color"},
		},
		Credentials: algoliaTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_index: %v", err)
	}
	if method != http.MethodPost || path != "/1/indexes/products/query" {
		t.Fatalf("request = %s %s", method, path)
	}
	if applicationID != "APP1" || apiKey != "test-key" {
		t.Fatalf("headers = application id %q, api key %q", applicationID, apiKey)
	}
	if body["query"] != "shoe" || body["hitsPerPage"] != float64(5) {
		t.Fatalf("body = %#v", body)
	}
	if facets, _ := body["facets"].([]any); len(facets) != 2 {
		t.Fatalf("facets = %#v", body["facets"])
	}
	if out.(map[string]any)["nbHits"] != float64(1) {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAlgoliaGetRecord(t *testing.T) {
	t.Parallel()

	var path, attributes string
	executor := newAlgoliaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		attributes = r.URL.Query().Get("attributesToRetrieve")
		_, _ = io.WriteString(w, `{"objectID":"42","name":"Widget"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "algolia.get_record",
		Input:       map[string]any{"indexName": "products", "objectID": "42", "attributesToRetrieve": []any{"name", "price"}},
		Credentials: algoliaTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_record: %v", err)
	}
	if path != "/1/indexes/products/42" || attributes != "name,price" {
		t.Fatalf("request = %s attributes %q", path, attributes)
	}
	if out.(map[string]any)["name"] != "Widget" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAlgoliaSaveRule(t *testing.T) {
	t.Parallel()

	var method, path, forward string
	var body map[string]any
	executor := newAlgoliaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, forward = r.Method, r.URL.Path, r.URL.Query().Get("forwardToReplicas")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"taskID":7,"objectID":"rule-1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "algolia.save_rule",
		Input:       map[string]any{"indexName": "products", "forwardToReplicas": true, "rule": map[string]any{"objectID": "rule-1", "condition": map[string]any{}}},
		Credentials: algoliaTestCredentials,
	})
	if err != nil {
		t.Fatalf("save_rule: %v", err)
	}
	if method != http.MethodPut || path != "/1/indexes/products/rules/rule-1" || forward != "true" {
		t.Fatalf("request = %s %s forward %q", method, path, forward)
	}
	if body["objectID"] != "rule-1" {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["taskID"] != float64(7) {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAlgoliaErrors(t *testing.T) {
	t.Parallel()

	var status int
	executor := newAlgoliaTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"upstream says no"}`)
	})

	for name, test := range map[string]struct {
		status int
		action string
		input  map[string]any
		code   string
	}{
		"bad request":      {http.StatusBadRequest, "algolia.list_indices", nil, "invalid_input"},
		"record not found": {http.StatusNotFound, "algolia.get_record", map[string]any{"indexName": "i", "objectID": "x"}, "invalid_input"},
		"unauthorized":     {http.StatusUnauthorized, "algolia.list_indices", nil, "provider_error"},
		"upstream failure": {http.StatusInternalServerError, "algolia.list_indices", nil, "provider_error"},
		"rate limited":     {http.StatusTooManyRequests, "algolia.list_indices", nil, "rate_limited"},
	} {
		t.Run(name, func(t *testing.T) {
			status = test.status
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       test.input,
				Credentials: algoliaTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAlgoliaInvalidInputAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newAlgoliaTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "algolia.search_index",
		Credentials: algoliaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for name, credentials := range map[string]string{
		"missing":        ``,
		"no application": `{"apiKey":"key"}`,
		"unsafe app id":  `{"apiKey":"key","applicationId":"bad/host"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "algolia.list_indices",
				Credentials: credentials,
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		})
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "algolia.unknown",
		Credentials: algoliaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
