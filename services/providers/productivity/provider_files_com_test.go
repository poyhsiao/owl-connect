package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const filesComTestCredentials = `{"apiKey":"secret","subdomain":"acme"}`

func filesComTestExecutor(t *testing.T, handler http.HandlerFunc) *filesComExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFilesComExecutor(nil)
	executor.client, executor.baseURL, executor.allowPrivateDownload = server.Client(), server.URL+"/api/rest/v1", true

	return executor
}

func filesComExecute(executor *filesComExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFilesComExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  map[string]string
		body   map[string]any
		out    string
		key    string
	}{
		{"files_com.list_folder", map[string]any{"path": "/docs/a b", "page": 2, "perPage": 50}, http.MethodGet, "/api/rest/v1/folders/docs/a%20b.json", map[string]string{"page": "2", "per_page": "50"}, nil, `{"entries":[{"path":"docs/file.txt"}]}`, "items"},
		{"files_com.get_file", map[string]any{"path": "/docs/file.txt"}, http.MethodGet, "/api/rest/v1/files/docs/file.txt.json", nil, nil, `{"path":"docs/file.txt","type":"file"}`, "file"},
		{"files_com.create_folder", map[string]any{"path": "/new/folder", "mkdirParents": true}, http.MethodPost, "/api/rest/v1/folders/new/folder.json", nil, map[string]any{"mkdir_parents": true}, `{"path":"new/folder"}`, "file"},
		{"files_com.update_metadata", map[string]any{"path": "/docs/file.txt", "customMetadata": map[string]any{"tag": "v1"}}, http.MethodPatch, "/api/rest/v1/files/docs/file.txt.json", nil, map[string]any{"custom_metadata": map[string]any{"tag": "v1"}}, `{"path":"docs/file.txt"}`, "file"},
		{"files_com.delete_file", map[string]any{"path": "/docs/file.txt"}, http.MethodDelete, "/api/rest/v1/files/docs/file.txt.json", nil, nil, `{}`, "deleted"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, apiKey string
			var query url.Values
			var body map[string]any
			executor := filesComTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, apiKey, query = r.Method, r.URL.EscapedPath(), r.Header.Get("x-filesapi-key"), r.URL.Query()
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.out))
			})

			out, err := filesComExecute(executor, tc.action, tc.input, filesComTestCredentials)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || apiKey != "secret" {
				t.Fatalf("request = %s %s apiKey=%q", method, path, apiKey)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			for key, want := range tc.body {
				if got, ok := body[key]; !ok || !reflect.DeepEqual(got, want) {
					t.Fatalf("body %s = %#v, want %#v", key, got, want)
				}
			}
			if _, ok := out.(map[string]any)[tc.key]; !ok {
				t.Fatalf("output missing %s: %#v", tc.key, out)
			}
		})
	}
}

func TestFilesComExecutorDownloadFile(t *testing.T) {
	t.Parallel()

	var serverURL string
	var uploaded []byte
	var uploadName string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/download" {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("hello files"))
			return
		}
		if r.URL.Path == "/api/rest/v1/files/docs/a.txt.json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"path":"docs/a.txt","display_name":"a.txt","type":"file","size":11,"download_uri":"` + serverURL + `/download"}`))
			return
		}
		t.Errorf("unexpected request %s", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	})
	serverURL = server.URL
	executor := NewFilesComExecutor(func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, _ string) (*models.FileRecord, error) {
		uploadName, uploaded = filename, body
		return &models.FileRecord{ID: 7, Size: int64(len(body)), Filename: filename}, nil
	})
	executor.client, executor.baseURL, executor.allowPrivateDownload = server.Client(), server.URL+"/api/rest/v1", true

	out, err := filesComExecute(executor, "files_com.download_file", map[string]any{"path": "/docs/a.txt"}, filesComTestCredentials)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if string(uploaded) != "hello files" || uploadName != "a.txt" {
		t.Fatalf("upload = %q name=%q", uploaded, uploadName)
	}
	record := out.(map[string]any)
	if record["name"] != "a.txt" || record["sizeBytes"] != 11 {
		t.Fatalf("output = %#v", record)
	}
}

func TestFilesComExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := filesComTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
	}{
		{"files_com.unknown", nil, filesComTestCredentials, contract.ErrActionNotFound.Code},
		{"files_com.list_folder", nil, filesComTestCredentials, contract.ErrInvalidInput.Code},
		{"files_com.get_file", nil, filesComTestCredentials, contract.ErrInvalidInput.Code},
		{"files_com.create_folder", nil, filesComTestCredentials, contract.ErrInvalidInput.Code},
		{"files_com.update_metadata", nil, filesComTestCredentials, contract.ErrInvalidInput.Code},
		{"files_com.delete_file", nil, filesComTestCredentials, contract.ErrInvalidInput.Code},
		{"files_com.download_file", nil, filesComTestCredentials, contract.ErrInvalidInput.Code},
		{"files_com.get_file", map[string]any{"path": "/a"}, `{"apiKey":"secret"}`, contract.ErrCredentialInvalid.Code},
		{"files_com.get_file", map[string]any{"path": "/a"}, `{"apiKey":"secret","subdomain":"bad.host"}`, contract.ErrCredentialInvalid.Code},
	}
	for _, tc := range cases {
		_, err := filesComExecute(executor, tc.action, tc.input, tc.credentials)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFilesComExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := filesComTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" ","subdomain":"acme"}`} {
		_, err := filesComExecute(executor, "files_com.get_file", map[string]any{"path": "/a"}, credentials)
		if err == nil {
			t.Fatalf("expected credential error for %q", credentials)
		}
	}
	_, err := filesComExecute(executor, "files_com.get_file", map[string]any{"path": "/a"}, filesComTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := filesComTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = filesComExecute(rateLimited, "files_com.get_file", map[string]any{"path": "/a"}, filesComTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
