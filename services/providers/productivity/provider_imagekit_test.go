package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const imagekitCredentials = `{"apiKey":"ik-secret-key"}`

func newImagekitTestExecutor(t *testing.T, handler http.HandlerFunc) *imagekitExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewImagekitExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestImagekitActions(t *testing.T) {
	t.Parallel()

	var gotAuth, gotMethod, gotPath, gotQuery string
	var gotBody map[string]any
	executor := newImagekitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotMethod = r.Header.Get("authorization"), r.Method
		gotPath, gotQuery = r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		}
		switch {
		case r.URL.Path == "/v1/files" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"fileId":"f1"}]`)
		case r.URL.Path == "/v1/files/purge" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"requestId":"req-1"}`)
		case strings.HasPrefix(r.URL.EscapedPath(), "/v1/files/purge/"):
			_, _ = io.WriteString(w, `{"status":"Completed"}`)
		case strings.HasSuffix(r.URL.Path, "/details"):
			_, _ = io.WriteString(w, `{"fileId":"f/1"}`)
		case strings.HasSuffix(r.URL.Path, "/metadata") || r.URL.Path == "/v1/metadata":
			_, _ = io.WriteString(w, `{"width":800,"height":600}`)
		case r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, ``)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	assets, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "imagekit.list_assets",
		Input:       map[string]any{"fileType": "image", "limit": float64(10), "sort": "ASC_CREATED"},
		Credentials: imagekitCredentials,
	})
	if err != nil || gotAuth != "Basic "+base64.StdEncoding.EncodeToString([]byte("ik-secret-key:")) {
		t.Fatalf("list_assets = %#v, auth=%q, %v", assets, gotAuth, err)
	}
	if gotQuery != "fileType=image&limit=10&sort=ASC_CREATED" {
		t.Fatalf("query = %q", gotQuery)
	}
	if len(assets.(map[string]any)["assets"].([]any)) != 1 {
		t.Fatalf("assets = %#v", assets)
	}

	details, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "imagekit.get_file_details", Input: map[string]any{"fileId": "f/1"},
		Credentials: imagekitCredentials,
	})
	if err != nil || gotPath != "/v1/files/f%2F1/details" || details.(map[string]any)["asset"].(map[string]any)["fileId"] != "f/1" {
		t.Fatalf("get_file_details = %#v, path=%q, %v", details, gotPath, err)
	}
	meta, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "imagekit.get_uploaded_file_metadata", Input: map[string]any{"fileId": "f1"},
		Credentials: imagekitCredentials,
	})
	if err != nil || meta.(map[string]any)["metadata"].(map[string]any)["width"] != float64(800) {
		t.Fatalf("get_uploaded_file_metadata = %#v, %v", meta, err)
	}
	remote, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "imagekit.get_remote_file_metadata", Input: map[string]any{"url": "https://example.com/a.png"},
		Credentials: imagekitCredentials,
	})
	if err != nil || gotQuery != "url=https%3A%2F%2Fexample.com%2Fa.png" || remote.(map[string]any)["metadata"] == nil {
		t.Fatalf("get_remote_file_metadata = %#v, query=%q, %v", remote, gotQuery, err)
	}
	deleted, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "imagekit.delete_file", Input: map[string]any{"fileId": "f1"}, Credentials: imagekitCredentials,
	})
	if err != nil || gotMethod != http.MethodDelete || deleted.(map[string]any)["deleted"] != true {
		t.Fatalf("delete_file = %#v, %s, %v", deleted, gotMethod, err)
	}
	purge, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "imagekit.purge_cache", Input: map[string]any{"url": "https://example.com/a.png"},
		Credentials: imagekitCredentials,
	})
	if err != nil || gotBody["url"] != "https://example.com/a.png" || purge.(map[string]any)["requestId"] != "req-1" {
		t.Fatalf("purge_cache = %#v, %v", purge, err)
	}
	status, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "imagekit.get_purge_status", Input: map[string]any{"requestId": "req-1"},
		Credentials: imagekitCredentials,
	})
	if err != nil || status.(map[string]any)["status"] != "Completed" {
		t.Fatalf("get_purge_status = %#v, %v", status, err)
	}
}

func TestImagekitInputValidation(t *testing.T) {
	t.Parallel()

	executor := newImagekitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing fileId", "imagekit.get_file_details", map[string]any{}},
		{"missing uploaded fileId", "imagekit.get_uploaded_file_metadata", map[string]any{}},
		{"missing url", "imagekit.get_remote_file_metadata", map[string]any{}},
		{"missing delete fileId", "imagekit.delete_file", map[string]any{}},
		{"missing purge url", "imagekit.purge_cache", map[string]any{}},
		{"missing requestId", "imagekit.get_purge_status", map[string]any{}},
		{"bad fileType", "imagekit.list_assets", map[string]any{"fileType": "video"}},
		{"limit too high", "imagekit.list_assets", map[string]any{"limit": float64(1001)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: imagekitCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestImagekitCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newImagekitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "imagekit.list_assets", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow ik-secret-key"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad ik-secret-key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newImagekitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "imagekit.list_assets", Input: map[string]any{}, Credentials: imagekitCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "ik-secret-key") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestImagekitUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewImagekitExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "imagekit.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
