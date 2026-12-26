package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const karakeepTestCredentials = `{"apiKey":"secret"}`

func newKarakeepTestExecutor(t *testing.T, handler http.HandlerFunc) *KarakeepExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &KarakeepExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestKarakeepActions(t *testing.T) {
	t.Parallel()

	executor := newKarakeepTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch {
		case r.URL.Path == "/users/me":
			_, _ = w.Write([]byte(`{"id":"u1","name":"Ada"}`))
		case r.URL.Path == "/bookmarks" && r.Method == http.MethodGet:
			if r.URL.Query().Get("limit") != "10" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"bookmarks":[{"id":"b1"}],"nextCursor":null}`))
		case r.URL.Path == "/bookmarks" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["type"] != "link" || body["url"] != "https://example.test" {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"id":"b2","type":"link"}`))
		case r.URL.Path == "/bookmarks/b1" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"b1","title":"Hat"}`))
		case r.URL.Path == "/bookmarks/b1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/bookmarks/search":
			if r.URL.Query().Get("q") != "hat" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"bookmarks":[{"id":"b1"}]}`))
		case r.URL.Path == "/bookmarks/b1/tags":
			_, _ = w.Write([]byte(`{"attached":["t1"]}`))
		case r.URL.Path == "/lists" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"lists":[{"id":"l1"}]}`))
		case r.URL.Path == "/lists/l1/bookmarks/b1":
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/tags" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"tags":[{"id":"t1"}]}`))
		case r.URL.Path == "/feeds" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"feeds":[{"id":"f1"}]}`))
		case r.URL.Path == "/highlights" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"highlights":[{"id":"h1"}]}`))
		case r.URL.Path == "/backups" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"backups":[{"id":"bk1"}]}`))
		case r.URL.Path == "/assets" && r.Method == http.MethodPost:
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart: %v", err)
			}
			_, _ = w.Write([]byte(`{"assetId":"a1"}`))
		case r.URL.Path == "/assets/a1/signed-url":
			_, _ = w.Write([]byte(`{"url":"https://example.test/signed"}`))
		case r.URL.Path == "/admin/jobs/trigger/reindex":
			_, _ = w.Write([]byte(`{"queued":true}`))
		default:
			t.Errorf("request = %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"karakeep.get_current_user", nil},
		{"karakeep.list_bookmarks", map[string]any{"limit": 10}},
		{"karakeep.create_bookmark", map[string]any{"type": "link", "url": "https://example.test"}},
		{"karakeep.get_bookmark", map[string]any{"bookmarkId": "b1"}},
		{"karakeep.delete_bookmark", map[string]any{"bookmarkId": "b1"}},
		{"karakeep.search_bookmarks", map[string]any{"q": "hat"}},
		{"karakeep.attach_tags_to_bookmark", map[string]any{"bookmarkId": "b1", "tags": []any{"t1"}}},
		{"karakeep.list_lists", nil},
		{"karakeep.add_bookmark_to_list", map[string]any{"listId": "l1", "bookmarkId": "b1"}},
		{"karakeep.list_tags", nil},
		{"karakeep.list_feeds", nil},
		{"karakeep.list_highlights", nil},
		{"karakeep.list_backups", nil},
		{"karakeep.get_asset_signed_url", map[string]any{"assetId": "a1"}},
		{"karakeep.admin_trigger_reindex", nil},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: karakeepTestCredentials, Input: test.input,
		})
		if err != nil || out == nil {
			t.Fatalf("%s = %#v, %v", test.action, out, err)
		}
	}
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "karakeep.upload_asset", Credentials: karakeepTestCredentials,
		Input: map[string]any{"file": map[string]any{
			"name": "a.txt", "mimeType": "text/plain",
			"content": base64.StdEncoding.EncodeToString([]byte("hello")),
		}},
	})
	if err != nil || out.(map[string]any)["assetId"] != "a1" {
		t.Fatalf("upload_asset = %#v, %v", out, err)
	}
}

func TestKarakeepValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newKarakeepTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad token secret"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "karakeep.create_bookmark", Credentials: karakeepTestCredentials, Input: map[string]any{"type": "link"}},
		{ActionID: "karakeep.create_bookmark", Credentials: karakeepTestCredentials, Input: map[string]any{"type": "bogus"}},
		{ActionID: "karakeep.get_bookmark", Credentials: karakeepTestCredentials, Input: map[string]any{"bookmarkId": "../etc"}},
		{ActionID: "karakeep.search_bookmarks", Credentials: karakeepTestCredentials},
		{ActionID: "karakeep.list_bookmarks", Credentials: karakeepTestCredentials, Input: map[string]any{"sortOrder": "sideways"}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "karakeep.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "karakeep.get_current_user", Credentials: karakeepTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "karakeep.unknown", Credentials: karakeepTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
