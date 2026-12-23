package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cincopaTestCredentials = `{"apiKey":"token"}`

func cincopaTestExecutor(t *testing.T, handler http.HandlerFunc) *cincopaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &cincopaExecutor{client: server.Client(), baseURL: server.URL}
}

func cincopaExecute(executor *cincopaExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestCincopaRequests(t *testing.T) {
	t.Parallel()
	var query string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		if r.URL.Query().Get("api_token") != "token" {
			t.Errorf("api_token = %q", r.URL.Query().Get("api_token"))
		}
		switch r.URL.Path {
		case "/gallery.list.json":
			_, _ = w.Write([]byte(`{"workspace":"acme","galleries":[{"fid":"g1"}],"tag_cloud":{"promo":2},"items_data":{"page":1,"items_per_page":10,"items_count":3,"page_count":1}}`))
		case "/gallery.get_items.json":
			_, _ = w.Write([]byte(`{"fid":"g1","upload_url":"https://upload","claimed":"yes","spfid":"s1","folder":{"items":[{"id":7}],"items_data":{"page":2,"items_per_page":5,"items_count":1,"pages_count":3}}}`))
		case "/asset.list.json":
			_, _ = w.Write([]byte(`{"items":[{"rid":"r1"}],"items_data":{"page":1,"items_per_page":10,"items_count":1,"pages_count":1}}`))
		case "/asset.get_tags.json":
			_, _ = w.Write([]byte(`{"tag_cloud":{"hero":4}}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	})
	executor := &cincopaExecutor{client: server.Client(), baseURL: server.URL}

	out, err := cincopaExecute(executor, "cincopa.list_galleries", map[string]any{"search": "launch", "page": 2, "itemsPerPage": 5, "filterTags": []any{"a", "-b"}}, cincopaTestCredentials)
	if err != nil {
		t.Fatalf("list galleries: %v", err)
	}
	if query != "api_token=token&filter_tags=a%2C-b&items_per_page=5&page=2&search=launch" {
		t.Fatalf("query = %s", query)
	}
	galleries := out.(map[string]any)
	if galleries["workspace"] != "acme" || galleries["pagination"].(map[string]any)["pageCount"] != 1 || galleries["tagCloud"].(map[string]any)["promo"] != 2 {
		t.Fatalf("out = %#v", out)
	}

	out, err = cincopaExecute(executor, "cincopa.list_gallery_items", map[string]any{"fid": "g1", "details": []any{"title"}, "itemsPerPage": 5}, cincopaTestCredentials)
	if err != nil {
		t.Fatalf("list gallery items: %v", err)
	}
	items := out.(map[string]any)
	if items["uploadUrl"] != "https://upload" || items["spfid"] != "s1" || items["pagination"].(map[string]any)["pageCount"] != 3 {
		t.Fatalf("out = %#v", out)
	}
	if len(items["items"].([]any)) != 1 {
		t.Fatalf("items = %#v", items["items"])
	}

	out, err = cincopaExecute(executor, "cincopa.list_assets", map[string]any{"types": []any{"image"}, "referenceId": "ref"}, cincopaTestCredentials)
	if err != nil {
		t.Fatalf("list assets: %v", err)
	}
	if len(out.(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = cincopaExecute(executor, "cincopa.list_asset_tags", nil, cincopaTestCredentials)
	if err != nil {
		t.Fatalf("list asset tags: %v", err)
	}
	if out.(map[string]any)["tagCloud"].(map[string]any)["hero"] != 4 {
		t.Fatalf("out = %#v", out)
	}
}

func TestCincopaInvalidInput(t *testing.T) {
	t.Parallel()
	executor := &cincopaExecutor{client: http.DefaultClient, baseURL: "https://api.cincopa.com/v2"}

	for _, tc := range []struct {
		name  string
		input map[string]any
	}{
		{name: "missing fid", input: map[string]any{}},
		{name: "zero page", input: map[string]any{"page": 0}},
		{name: "empty tag array", input: map[string]any{"filterTags": []any{}}},
		{name: "non-string tag", input: map[string]any{"filterTags": []any{1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			action := "cincopa.list_galleries"
			if tc.name == "missing fid" {
				action = "cincopa.list_gallery_items"
			}
			_, err := cincopaExecute(executor, action, tc.input, cincopaTestCredentials)
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestCincopaUpstreamError(t *testing.T) {
	t.Parallel()
	executor := cincopaTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})

	_, err := cincopaExecute(executor, "cincopa.list_asset_tags", nil, cincopaTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if err == nil || err.Error() == "" || strings.Contains(err.Error(), "token") {
		t.Fatalf("err = %v", err)
	}
}

func TestCincopaCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := &cincopaExecutor{client: http.DefaultClient, baseURL: "https://api.cincopa.com/v2"}

	for _, credentials := range []string{"", `{}`, `{"apiKey":""}`, `not-json`} {
		_, err := cincopaExecute(executor, "cincopa.list_asset_tags", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestCincopaUnknownAction(t *testing.T) {
	t.Parallel()
	executor := &cincopaExecutor{client: http.DefaultClient, baseURL: "https://api.cincopa.com/v2"}

	_, err := cincopaExecute(executor, "cincopa.nope", nil, cincopaTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
