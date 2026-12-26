package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const zlibraryTestCredential = `{"email":"reader@example.com","password":"zlib-password"}`

func newZLibraryTestExecutor(t *testing.T, handler http.HandlerFunc) *zlibraryExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	upload := func(_ context.Context, _ *models.RuntimeToken, name string, body []byte, mimeType string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 9, Filename: name, Size: int64(len(body)), Mime: &mimeType}, nil
	}
	return &zlibraryExecutor{client: server.Client(), baseURL: server.URL, upload: upload}
}

func TestZLibraryActions(t *testing.T) {
	t.Parallel()

	executor := newZLibraryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/eapi/user/login":
			if err := r.ParseForm(); err != nil || r.Form.Get("email") != "reader@example.com" || r.Form.Get("password") != "zlib-password" {
				t.Errorf("login form = %v", r.Form)
			}
			_, _ = w.Write([]byte(`{"success":1,"user":{"id":"7","remix_userkey":"session-key"}}`))
		case "/eapi/book/search":
			if r.Header.Get("cookie") != "remix_userid=7; remix_userkey=session-key" {
				t.Errorf("cookie = %s", r.Header.Get("cookie"))
			}
			_, _ = w.Write([]byte(`{"success":1,"total":1,"books":[{"id":"42","title":"Go","author":"A","hash":"h1","filesize":"1MB"}]}`))
		case "/eapi/book/42/h1":
			_, _ = w.Write([]byte(`{"success":1,"book":{"id":"42","title":"Go"}}`))
		case "/eapi/user/profile":
			_, _ = w.Write([]byte(`{"success":1,"user":{"downloads_today":2,"downloads_limit":10}}`))
		case "/eapi/book/recently":
			_, _ = w.Write([]byte(`{"success":1,"books":[{"id":"99","title":"Recent"}]}`))
		case "/eapi/book/42/h1/file":
			_, _ = w.Write([]byte(`{"success":1,"file":{"downloadLink":"/download/42"}}`))
		case "/download/42":
			_, _ = w.Write([]byte("PDF-content"))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zlibrary.search_books", Credentials: zlibraryTestCredential,
		Input: map[string]any{"message": "golang", "languages": []any{"English"}},
	})
	if err != nil {
		t.Fatalf("search_books: %v", err)
	}
	books := out.(map[string]any)["books"].([]map[string]any)
	if len(books) != 1 || books[0]["title"] != "Go" || out.(map[string]any)["total"] != 1 {
		t.Fatalf("search_books = %#v", out)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zlibrary.get_book_metadata", Credentials: zlibraryTestCredential,
		Input: map[string]any{"id": "42", "hash": "h1"},
	})
	if err != nil || out.(map[string]any)["book"].(map[string]any)["title"] != "Go" {
		t.Fatalf("get_book_metadata = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zlibrary.get_download_limits", Credentials: zlibraryTestCredential,
	})
	if err != nil || out.(map[string]any)["limits"].(map[string]any)["daily_remaining"] != 8 {
		t.Fatalf("get_download_limits = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zlibrary.get_recent_books", Credentials: zlibraryTestCredential,
	})
	if err != nil || len(out.(map[string]any)["books"].([]map[string]any)) != 1 {
		t.Fatalf("get_recent_books = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zlibrary.download_book_to_file", Credentials: zlibraryTestCredential,
		Input: map[string]any{"id": "42", "hash": "h1"},
	})
	if err != nil || out.(map[string]any)["file"].(map[string]any)["downloadUrl"] != "/v1/files/9" {
		t.Fatalf("download_book_to_file = %#v, %v", out, err)
	}
}

func TestZLibraryErrors(t *testing.T) {
	t.Parallel()

	executor := newZLibraryTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"success":0,"error":"bad password zlib-password"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zlibrary.get_recent_books", Credentials: zlibraryTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "zlib-password") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credential := range []string{``, `not-json`, `{"email":"a@b.com"}`, `{"email":"a@b.com","password":"p","eapiDomain":"https://z-library.ec/path"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "zlibrary.get_recent_books", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "zlibrary.search_books", Credentials: zlibraryTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zlibrary.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
