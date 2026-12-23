package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const agilityTestCredentials = `{"apiKey":"key","guid":"guid-1"}`

func agilityTestExecutor(t *testing.T, handler http.HandlerFunc) *agilityExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &agilityExecutor{client: server.Client(), baseURL: server.URL}
}

func agilityExecute(executor *agilityExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAgilityContentRequests(t *testing.T) {
	t.Parallel()
	var path string
	var query url.Values
	var apiKey string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		path, query, apiKey = r.URL.Path, r.URL.Query(), r.Header.Get("APIKey")
		switch r.URL.Path {
		case "/g/fetch/contentmodels":
			_, _ = io.WriteString(w, `[{"id":1},{"id":2}]`)
		case "/g/fetch/en-US/sitemap/flat/website":
			_, _ = io.WriteString(w, `{"/":{"page":1}}`)
		case "/g/fetch/en-US/sitemap/nested/website":
			_, _ = io.WriteString(w, `[{"path":"/"}]`)
		default:
			_, _ = io.WriteString(w, `{"items":[],"total":0}`)
		}
	})
	executor := &agilityExecutor{client: server.Client(), baseURL: server.URL}

	out, err := agilityExecute(executor, "agility.list_content_models", map[string]any{"guid": "g", "apiType": "fetch"}, agilityTestCredentials)
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	if path != "/g/fetch/contentmodels" || apiKey != "key" || len(out.(map[string]any)["models"].([]any)) != 2 {
		t.Fatalf("path = %s key = %s out = %#v", path, apiKey, out)
	}

	out, err = agilityExecute(executor, "agility.get_content_list", map[string]any{
		"guid": "g", "apiType": "fetch", "locale": "en-US", "referenceName": "posts",
		"take": 10, "skip": 0, "contentLinkDepth": 2, "expandAllContentLinks": true,
		"fields": "title", "filter": "x", "sort": "fields.title", "direction": "asc",
	}, agilityTestCredentials)
	if err != nil {
		t.Fatalf("get list: %v", err)
	}
	if path != "/g/fetch/en-US/list/posts" {
		t.Fatalf("path = %s", path)
	}
	if query.Get("Take") != "10" || query.Get("Skip") != "0" || query.Get("ContentLinkDepth") != "2" ||
		query.Get("ExpandAllContentLinks") != "true" || query.Get("Fields") != "title" ||
		query.Get("Filter") != "x" || query.Get("Sort") != "fields.title" || query.Get("Direction") != "asc" {
		t.Fatalf("query = %s", query.Encode())
	}
	if _, ok := out.(map[string]any)["list"]; !ok {
		t.Fatalf("out = %#v", out)
	}

	if _, err := agilityExecute(executor, "agility.get_page", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en-US", "id": 3}, agilityTestCredentials); err != nil {
		t.Fatalf("get page: %v", err)
	}
	if path != "/g/fetch/en-US/page/3" {
		t.Fatalf("path = %s", path)
	}

	out, err = agilityExecute(executor, "agility.get_flat_sitemap", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en-US", "channelName": "website"}, agilityTestCredentials)
	if err != nil {
		t.Fatalf("flat sitemap: %v", err)
	}
	if _, ok := out.(map[string]any)["sitemap"].(map[string]any); !ok {
		t.Fatalf("out = %#v", out)
	}

	out, err = agilityExecute(executor, "agility.get_nested_sitemap", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en-US", "channelName": "website"}, agilityTestCredentials)
	if err != nil {
		t.Fatalf("nested sitemap: %v", err)
	}
	if _, ok := out.(map[string]any)["sitemap"].([]any); !ok {
		t.Fatalf("out = %#v", out)
	}
}

func TestAgilityIdentity(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/guid-1/fetch/contentmodels" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[{"id":1}]`)
	})
	executor := &agilityExecutor{client: server.Client(), baseURL: server.URL}

	identity, err := executor.QueryIdentity(context.Background(), agilityTestCredentials)
	if err != nil || identity != "guid-1" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}
	identity, err = executor.QueryIdentity(context.Background(), `{"apiKey":"key"}`)
	if err != nil || identity != "" {
		t.Fatalf("identity = %q err = %v", identity, err)
	}

	status := http.StatusUnauthorized
	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"bad key"}`)
	})
	executor = &agilityExecutor{client: server.Client(), baseURL: server.URL}
	_, err = executor.QueryIdentity(context.Background(), agilityTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestAgilityInvalidInput(t *testing.T) {
	t.Parallel()
	executor := agilityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"agility.list_content_models", map[string]any{}},
		{"agility.list_content_models", map[string]any{"guid": "g", "apiType": "other"}},
		{"agility.get_content_list", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en", "referenceName": "p", "take": 0}},
		{"agility.get_content_list", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en", "referenceName": "p", "take": 251}},
		{"agility.get_content_list", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en", "referenceName": "p", "skip": -1}},
		{"agility.get_content_list", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en", "referenceName": "p", "contentLinkDepth": 6}},
		{"agility.get_content_item", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en", "id": 0}},
		{"agility.get_page", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en"}},
		{"agility.get_flat_sitemap", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en"}},
		{"agility.get_nested_sitemap", map[string]any{"guid": "g", "apiType": "fetch"}},
	} {
		_, err := agilityExecute(executor, test.action, test.input, agilityTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := agilityExecute(executor, "agility.unknown", map[string]any{"guid": "g", "apiType": "fetch"}, agilityTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAgilityUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"agility says no"}`)
	})
	executor := &agilityExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := agilityExecute(executor, "agility.get_content_list", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en", "referenceName": "p"}, agilityTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAgilityCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := agilityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := agilityExecute(executor, "agility.list_content_models", map[string]any{"guid": "g", "apiType": "fetch"}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAgilityInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, response := range map[string]string{
		"models":       `{"not":"an array"}`,
		"flat sitemap": `[]`,
		"nested":       `{}`,
		"invalid json": `not json`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := agilityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, response)
			})
			action, input := "agility.list_content_models", map[string]any{"guid": "g", "apiType": "fetch"}
			switch name {
			case "flat sitemap":
				action, input = "agility.get_flat_sitemap", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en", "channelName": "c"}
			case "nested":
				action, input = "agility.get_nested_sitemap", map[string]any{"guid": "g", "apiType": "fetch", "locale": "en", "channelName": "c"}
			}
			_, err := agilityExecute(executor, action, input, agilityTestCredentials)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}
