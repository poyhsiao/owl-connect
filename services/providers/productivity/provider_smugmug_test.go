package productivity

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const smugmugTestCredentials = `{"apiKey":"smugmug-secret"}`

func newSmugmugTestExecutor(t *testing.T, handler http.HandlerFunc) *smugmugExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSmugmugExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v2"
	return executor
}

func TestSmugmugActions(t *testing.T) {
	t.Parallel()

	var executor *smugmugExecutor
	executor = newSmugmugTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("APIKey"); got != "smugmug-secret" {
			t.Errorf("APIKey = %q", got)
		}
		uri := func(path string) string { return fmt.Sprintf("%s%s", executor.baseURL, path) }
		switch r.URL.Path {
		case "/api/v2/user/apidemo":
			_, _ = fmt.Fprintf(w, `{"Response":{"User":{"NickName":"apidemo","Uris":{"UserProfile":"%s", "Node":"%s", "Features":"%s", "BioImage":"%s", "UserFeaturedAlbums":"%s"}}}}`,
				uri("/user/apidemo!profile"), uri("/node/root"), uri("/user/apidemo!features"), uri("/user/apidemo!bioimage"), uri("/user/apidemo!featuredalbums"))
		case "/api/v2/user/apidemo!profile":
			_, _ = w.Write([]byte(`{"Response":{"UserProfile":{"Name":"Demo"}}}`))
		case "/api/v2/user/apidemo!features":
			_, _ = w.Write([]byte(`{"Response":{"Features":{"Social":true}}}`))
		case "/api/v2/folder/user/apidemo":
			_, _ = fmt.Fprintf(w, `{"Response":{"Folder":{"FolderID":"f-root","Uris":{"Folders":"%s","FolderAlbums":"%s"}}}}`,
				uri("/node/root!children"), uri("/node/root!albums"))
		case "/api/v2/node/root":
			_, _ = w.Write([]byte(`{"Response":{"Node":{"NodeID":"root","Type":"Folder","Uris":{"Folders":"` + uri("/node/root!children") + `","FolderAlbums":"` + uri("/node/root!albums") + `"}}}}`))
		case "/api/v2/node/root!children":
			_, _ = w.Write([]byte(`{"Response":{"Folders":[{"NodeID":"f1"}]}}`))
		case "/api/v2/node/root!albums":
			_, _ = w.Write([]byte(`{"Response":{"Albums":[{"AlbumKey":"a1"}]}}`))
		case "/api/v2/album/a1":
			_, _ = fmt.Fprintf(w, `{"Response":{"Album":{"Key":"a1","Uris":{"AlbumImages":"%s","HighlightImage":"%s"}}}}`,
				uri("/album/a1!images"), uri("/album/a1!highlightimage"))
		case "/api/v2/album/a1!images":
			_, _ = w.Write([]byte(`{"Response":{"AlbumImages":[{"ImageKey":"i1"}]}}`))
		case "/api/v2/image/i1":
			_, _ = fmt.Fprintf(w, `{"Response":{"Image":{"Key":"i1","Uris":{"ImageMetadata":"%s","ImageSizeDetails":"%s"}}}}`,
				uri("/image/i1!metadata"), uri("/image/i1!sizes"))
		case "/api/v2/image/i1!sizes":
			_, _ = w.Write([]byte(`{"Response":{"ImageSizeDetails":{"UsableSizes":["Medium"],"ImageSizeMedium":{"Url":"https://example.com/m.jpg","Width":640}}}}`))
		case "/api/v2/user/apidemo!imagesearch":
			_, _ = w.Write([]byte(`{"Response":{"Image":[{"ImageKey":"i1"}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"Message":"unhandled ` + r.URL.Path + `"}`))
		}
	})

	cases := []struct {
		action  string
		input   map[string]any
		wantKey string
	}{
		{action: "smugmug.get_user", input: map[string]any{"nickname": "apidemo"}, wantKey: "user"},
		{action: "smugmug.get_user_profile", input: map[string]any{"nickname": "apidemo"}, wantKey: "userProfile"},
		{action: "smugmug.get_folder_details", input: map[string]any{"nodeId": "root"}, wantKey: "folder"},
		{action: "smugmug.get_folder_subfolders", input: map[string]any{"nickname": "apidemo"}, wantKey: "folders"},
		{action: "smugmug.get_folder_albums", input: map[string]any{"nickname": "apidemo"}, wantKey: "albums"},
		{action: "smugmug.get_album", input: map[string]any{"albumKey": "a1"}, wantKey: "album"},
		{action: "smugmug.get_album_images", input: map[string]any{"albumKey": "a1"}, wantKey: "albumImages"},
		{action: "smugmug.get_image", input: map[string]any{"imageKey": "i1"}, wantKey: "image"},
		{action: "smugmug.get_image_sizes", input: map[string]any{"imageKey": "i1"}, wantKey: "sizes"},
		{action: "smugmug.search_user_content", input: map[string]any{"nickname": "apidemo", "query": "sunset"}, wantKey: "images"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: smugmugTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSmugmugValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSmugmugTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"Message":"invalid smugmug-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smugmug.get_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smugmug.get_user", Credentials: smugmugTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smugmug.unknown", Credentials: smugmugTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smugmug.get_user", Credentials: smugmugTestCredentials, Input: map[string]any{"nickname": "apidemo"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "smugmug-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSmugmugTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"Message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smugmug.get_user", Credentials: smugmugTestCredentials, Input: map[string]any{"nickname": "apidemo"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
