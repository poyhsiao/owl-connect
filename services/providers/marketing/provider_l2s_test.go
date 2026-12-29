package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestL2SExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, authorization, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.Header.Get("Authorization"), string(raw)}
		w.Header().Set("content-type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/url":
			_, _ = io.WriteString(w, `{"ok":true,"response":{"message":"created","data":{"id":"abc"}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/url/abc":
			_, _ = io.WriteString(w, `{"ok":true,"response":{"message":"ok","data":{"id":"abc"}}}`)
		case r.Method == http.MethodPut && r.URL.Path == "/url/abc":
			_, _ = io.WriteString(w, `{"ok":true,"response":{"message":"updated","data":{"id":"abc"}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"response":{"message":"missing"}}`)
		}
	})
	executor := NewL2SExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"l2s-secret"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "l2s.shorten_url",
		Credentials: credentials,
		Input:       map[string]any{"url": "https://example.com", "title": "Example", "tags": []any{"a", 1}},
	})
	if err != nil {
		t.Fatalf("shorten_url: %v", err)
	}
	if last.method != http.MethodPost || last.path != "/url" || last.authorization != "Bearer l2s-secret" {
		t.Fatalf("request = %#v", last)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(last.body), &body)
	if body["url"] != "https://example.com" || body["title"] != "Example" {
		t.Fatalf("body = %#v", body)
	}
	if tags, ok := body["tags"].([]any); !ok || len(tags) != 1 || tags[0] != "a" {
		t.Fatalf("tags = %#v", body["tags"])
	}
	if out.(map[string]any)["ok"] != true {
		t.Fatalf("out = %#v", out)
	}

	for _, tc := range []struct {
		action string
		method string
		input  map[string]any
	}{
		{"l2s.get_url_details", http.MethodGet, map[string]any{"id": "abc"}},
		{"l2s.update_url_details", http.MethodPut, map[string]any{"id": "abc", "url": "https://example.org"}},
	} {
		last = recorded{}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != "/url/abc" || last.authorization != "Bearer l2s-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "l2s.shorten_url", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "l2s.get_url_details", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "l2s.shorten_url"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "l2s.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"response":{"message":"rate limit for l2s-secret"}}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "l2s.get_url_details", Credentials: credentials, Input: map[string]any{"id": "abc"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "l2s-secret") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
