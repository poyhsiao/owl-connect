package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func freepikTestExecutor(t *testing.T, handler http.HandlerFunc) *freepikExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFreepikExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func freepikExecute(executor *freepikExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFreepikSearchResources(t *testing.T) {
	t.Parallel()
	var path, apiKey string
	var query map[string][]string
	executor := freepikTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, apiKey, query = r.URL.Path, r.Header.Get("x-magnific-api-key"), r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[{"id":"r1"}],"meta":{"total":1}}`)
	})

	out, err := freepikExecute(executor, "freepik.search_resources", map[string]any{
		"term":           "cat",
		"acceptLanguage": "en",
		"filters": map[string]any{
			"contentType": map[string]any{"photo": true},
		},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/v1/resources" || apiKey != "secret" {
		t.Fatalf("request = %s key=%q", path, apiKey)
	}
	if query["term"][0] != "cat" || query["filters[content_type][photo]"][0] != "true" {
		t.Fatalf("query = %#v", query)
	}
	if len(out.(map[string]any)["resources"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreepikGetAndDownloadResource(t *testing.T) {
	t.Parallel()
	var path string
	executor := freepikTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		if strings.Contains(path, "/download/") {
			_, _ = io.WriteString(w, `{"data":{"filename":"a.png","url":"https://cdn.example/a.png","signed_url":"https://cdn.example/signed"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"id":"r1"}}`)
	})

	_, err := freepikExecute(executor, "freepik.get_resource", map[string]any{"resourceId": "r/1"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/v1/resources/r%2F1" {
		t.Fatalf("path = %s", path)
	}
	out, err := freepikExecute(executor, "freepik.download_resource", map[string]any{
		"resourceId": "r1",
		"format":     "png",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/v1/resources/r1/download/png" {
		t.Fatalf("path = %s", path)
	}
	if out.(map[string]any)["url"] != "https://cdn.example/a.png" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreepikValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := freepikTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, input := range []map[string]any{
		{"resourceId": "r1", "format": "png", "imageSize": "large"},
		{"filters": map[string]any{"ids": "1", "period": "today"}},
		{},
	} {
		var action string
		if _, ok := input["filters"]; ok {
			action = "freepik.search_resources"
		} else if _, ok := input["resourceId"]; ok {
			action = "freepik.download_resource"
		} else {
			action = "freepik.get_resource"
		}
		_, err := freepikExecute(executor, action, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := freepikExecute(executor, "freepik.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = freepikExecute(executor, "freepik.get_resource", map[string]any{"resourceId": "r1"}, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"limit"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := freepikTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := freepikExecute(executor, "freepik.get_resource", map[string]any{"resourceId": "r1"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
