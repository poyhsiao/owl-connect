package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

func fastNoteSyncTestCredentials(baseURL string) string {
	return `{"apiKey":"secret-fns-token","baseUrl":"` + baseURL + `"}`
}

func newFastNoteSyncTestExecutor(t *testing.T, handler http.HandlerFunc) (*fastNoteSyncExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFastNoteSyncExecutor(nil)
	executor.client = server.Client()

	return executor, fastNoteSyncTestCredentials(server.URL)
}

func TestFastNoteSyncActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  url.Values
		body   map[string]any
	}{
		{"fast_note_sync.get_current_user", nil, http.MethodGet, "/api/user/info", nil, nil},
		{"fast_note_sync.list_vaults", nil, http.MethodGet, "/api/vault", nil, nil},
		{"fast_note_sync.get_vault", map[string]any{"id": "v1"}, http.MethodGet, "/api/vault/get", url.Values{"id": {"v1"}}, nil},
		{"fast_note_sync.upsert_vault", map[string]any{"vault": "Main"}, http.MethodPost, "/api/vault", nil, map[string]any{"vault": "Main"}},
		{"fast_note_sync.delete_vault", map[string]any{"id": "v1"}, http.MethodDelete, "/api/vault", url.Values{"id": {"v1"}}, nil},
		{"fast_note_sync.list_notes", map[string]any{"vault": "Main", "page": float64(2)}, http.MethodGet, "/api/notes", url.Values{"vault": {"Main"}, "page": {"2"}}, nil},
		{"fast_note_sync.search_notes", map[string]any{"vault": "Main", "query": "todo", "field": "content"}, http.MethodGet, "/api/notes", url.Values{"keyword": {"todo"}, "searchMode": {"content"}, "searchContent": {"true"}}, nil},
		{"fast_note_sync.get_note", map[string]any{"vault": "Main", "path": "a.md"}, http.MethodGet, "/api/note", url.Values{"vault": {"Main"}, "path": {"a.md"}}, nil},
		{"fast_note_sync.upsert_note", map[string]any{"vault": "Main", "path": "a.md", "content": "hi"}, http.MethodPost, "/api/note", nil, map[string]any{"content": "hi"}},
		{"fast_note_sync.delete_note", map[string]any{"vault": "Main", "path": "a.md"}, http.MethodDelete, "/api/note", url.Values{"vault": {"Main"}, "path": {"a.md"}}, nil},
		{"fast_note_sync.list_attachments", map[string]any{"vault": "Main"}, http.MethodGet, "/api/files", url.Values{"vault": {"Main"}}, nil},
		{"fast_note_sync.delete_attachment", map[string]any{"vault": "Main", "path": "a.png", "pathHash": "h"}, http.MethodDelete, "/api/file", url.Values{"pathHash": {"h"}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			var gotBody map[string]any
			executor, credentials := newFastNoteSyncTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				if r.ContentLength != 0 {
					_ = json.NewDecoder(r.Body).Decode(&gotBody)
				}
				_, _ = io.WriteString(w, `{"code":200,"status":true,"data":{"ok":true},"rows":[],"pagination":{"page":1,"pageSize":10,"totalRows":0}}`)
			})
			out, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: credentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer secret-fns-token" {
				t.Errorf("request = %s %s auth=%q, want %s %s", gotMethod, gotPath, gotAuth, tc.method, tc.path)
			}
			for key, want := range tc.query {
				if gotQuery.Get(key) != want[0] {
					t.Errorf("query[%s] = %v, want %v", key, gotQuery[key], want)
				}
			}
			for key, want := range tc.body {
				if gotBody[key] != want {
					t.Errorf("body[%s] = %#v, want %#v", key, gotBody[key], want)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestFastNoteSyncAttachments(t *testing.T) {
	t.Parallel()

	var fileServerURL string
	var gotContentType string
	executor, credentials := newFastNoteSyncTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/file" {
			gotContentType = r.Header.Get("Content-Type")
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("parse multipart: %v", err)
			}
			if r.FormValue("vault") != "Main" || r.FormValue("path") != "img/a.png" {
				t.Errorf("form = %v", r.Form)
			}
			_, _ = io.WriteString(w, `{"code":200,"status":true,"data":{"path":"img/a.png"}}`)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/file" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("PNGDATA"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	fileServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("PNGDATA"))
	})
	fileServerURL = fileServer.URL + "/a.png"

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "fast_note_sync.upload_attachment",
		Input:       map[string]any{"vault": "Main", "path": "img/a.png", "fileUrl": fileServerURL},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("upload_attachment: %v", err)
	}
	if !strings.HasPrefix(gotContentType, "multipart/form-data;") {
		t.Errorf("content-type = %q", gotContentType)
	}

	var uploaded []byte
	executor.upload = func(_ context.Context, _ *models.RuntimeToken, name string, body []byte, mimeType string) (*models.FileRecord, error) {
		uploaded = body
		if name != "a.png" || mimeType != "image/png" {
			t.Errorf("upload args = %q %q", name, mimeType)
		}
		return &models.FileRecord{ID: 7, Filename: name, Size: int64(len(body))}, nil
	}
	out, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "fast_note_sync.download_attachment",
		Input:       map[string]any{"vault": "Main", "path": "img/a.png"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("download_attachment: %v", err)
	}
	if string(uploaded) != "PNGDATA" {
		t.Errorf("uploaded = %q", uploaded)
	}
	attachment, _ := out.(map[string]any)["attachment"].(map[string]any)
	if attachment["fileId"] != "7" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFastNoteSyncValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor, credentials := newFastNoteSyncTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"code":200,"status":true,"data":{}}`)
	})

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "fast_note_sync.search_notes", Input: map[string]any{"vault": "Main", "query": "q"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "fast_note_sync.get_current_user", Credentials: `{"apiKey":"k"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "fast_note_sync.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad, badCredentials := newFastNoteSyncTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret-fns-token"}`)
	})
	_, err = bad.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "fast_note_sync.get_current_user", Credentials: badCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-fns-token") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
