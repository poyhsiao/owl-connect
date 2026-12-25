package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newBuilderIoTestExecutor(t *testing.T, handler http.HandlerFunc) (*builderIoExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBuilderIoExecutor()
	executor.contentBaseURL = server.URL
	executor.writeBaseURL = server.URL

	return executor, `{"apiKey":"test-key"}`
}

func TestBuilderIoContentActions(t *testing.T) {
	t.Parallel()

	var gotAuth, gotAPIKey, gotQuery, lastMethod, lastPath, lastBody string
	executor, credentials := newBuilderIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotAPIKey = r.Header.Get("authorization"), r.URL.Query().Get("apiKey")
		gotQuery = r.URL.Query().Get("query")
		lastMethod, lastPath = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/content/page":
			_, _ = io.WriteString(w, `{"results":[{"id":"c1","name":"Home","modelId":"m","data":{"title":"Hi"}}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/content/post":
			_, _ = io.WriteString(w, `{"result":{"id":"c2","name":"Post","data":{}}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/write/page":
			_, _ = io.WriteString(w, `{"id":"c3","name":"New","data":{"a":1}}`)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/write/page/c3":
			_, _ = io.WriteString(w, `{"id":"c3","name":"Updated"}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/write/page/c3":
			_, _ = io.WriteString(w, `{"deleted":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "builder_io.list_content",
		Input:       map[string]any{"model": "page", "limit": float64(5), "query": map[string]any{"id": "c1"}, "includeRefs": true},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_content: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotAPIKey != "test-key" || gotQuery != `{"id":"c1"}` {
		t.Fatalf("list request = auth %q, apiKey %q, query %q", gotAuth, gotAPIKey, gotQuery)
	}
	payload := out.(map[string]any)
	if payload["count"] != 1 {
		t.Fatalf("count = %#v", payload["count"])
	}
	content := payload["results"].([]any)[0].(map[string]any)
	if content["id"] != "c1" || content["name"] != "Home" {
		t.Fatalf("content = %#v", content)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "builder_io.get_content",
		Input:       map[string]any{"model": "post", "id": "c2"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_content: %v", err)
	}
	if gotQuery != `{"id":"c2"}` {
		t.Fatalf("get query = %q", gotQuery)
	}
	if out.(map[string]any)["content"].(map[string]any)["id"] != "c2" {
		t.Fatalf("get content = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "builder_io.create_content",
		Input:       map[string]any{"model": "page", "name": "New", "data": map[string]any{"a": float64(1)}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_content: %v", err)
	}
	var body map[string]any
	if lastMethod != http.MethodPost || gotAuth != "Bearer test-key" {
		t.Fatalf("create request = %s auth %q", lastMethod, gotAuth)
	}
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil || body["name"] != "New" {
		t.Fatalf("create body = %q", lastBody)
	}
	if out.(map[string]any)["content"].(map[string]any)["id"] != "c3" {
		t.Fatalf("created = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "builder_io.update_content",
		Input:       map[string]any{"model": "page", "id": "c3", "name": "Updated"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("update_content: %v", err)
	}
	if lastMethod != http.MethodPatch || lastPath != "/api/v1/write/page/c3" {
		t.Fatalf("update request = %s %s", lastMethod, lastPath)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "builder_io.delete_content",
		Input:       map[string]any{"model": "page", "id": "c3"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("delete_content: %v", err)
	}
	if out.(map[string]any)["deleted"] != true || out.(map[string]any)["id"] != "c3" {
		t.Fatalf("deleted = %#v", out)
	}
}

func TestBuilderIoInvalidInput(t *testing.T) {
	t.Parallel()

	executor, credentials := newBuilderIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing model", "builder_io.list_content", map[string]any{}},
		{"missing get id", "builder_io.get_content", map[string]any{"model": "page"}},
		{"missing update id", "builder_io.update_content", map[string]any{"model": "page"}},
		{"missing delete model", "builder_io.delete_content", map[string]any{"id": "c1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: credentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBuilderIoUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"forbidden", http.StatusForbidden, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, "provider_error", http.StatusBadRequest},
		{"unprocessable", http.StatusUnprocessableEntity, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor, credentials := newBuilderIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"denied"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "builder_io.list_content", Input: map[string]any{"model": "page"}, Credentials: credentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBuilderIoCredentialErrors(t *testing.T) {
	t.Parallel()

	executor, _ := newBuilderIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "builder_io.list_content", Input: map[string]any{"model": "page"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
