package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const chatpdfTestCredentials = `{"apiKey":"sec_test"}`

func newChatpdfTestExecutor(t *testing.T, handler http.HandlerFunc) *chatpdfExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChatpdfExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestChatpdfActions(t *testing.T) {
	t.Parallel()

	t.Run("add source url", func(t *testing.T) {
		t.Parallel()

		var gotPath, gotKey string
		var gotBody map[string]any
		executor := newChatpdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotKey = r.URL.Path, r.Header.Get("x-api-key")
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			_, _ = io.WriteString(w, `{"sourceId":"src_1"}`)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "chatpdf.add_source_url",
			Input:       map[string]any{"url": "https://example.com/doc.pdf"},
			Credentials: chatpdfTestCredentials,
		})
		if err != nil {
			t.Fatalf("add_source_url: %v", err)
		}
		if gotPath != "/sources/add-url" || gotKey != "sec_test" {
			t.Fatalf("request = %s key %q", gotPath, gotKey)
		}
		if !reflect.DeepEqual(gotBody, map[string]any{"url": "https://example.com/doc.pdf"}) {
			t.Fatalf("body = %#v", gotBody)
		}
		if out.(map[string]any)["sourceId"] != "src_1" {
			t.Fatalf("out = %#v", out)
		}
	})

	t.Run("chat", func(t *testing.T) {
		t.Parallel()

		var gotPath string
		var gotBody map[string]any
		executor := newChatpdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			_, _ = io.WriteString(w, `{"content":"answer","references":[{"pageNumber":2}]}`)
		})
		messages := []any{map[string]any{"role": "user", "content": "question"}}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "chatpdf.chat",
			Input: map[string]any{
				"sourceId": "src_1", "messages": messages, "referenceSources": true,
			},
			Credentials: chatpdfTestCredentials,
		})
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if gotPath != "/chats/message" {
			t.Fatalf("path = %q", gotPath)
		}
		if !reflect.DeepEqual(gotBody, map[string]any{"sourceId": "src_1", "messages": messages, "referenceSources": true}) {
			t.Fatalf("body = %#v", gotBody)
		}
		payload := out.(map[string]any)
		if payload["content"] != "answer" {
			t.Fatalf("out = %#v", out)
		}
		if references, ok := payload["references"].([]any); !ok || len(references) != 1 {
			t.Fatalf("references = %#v", payload["references"])
		}
	})

	t.Run("delete sources", func(t *testing.T) {
		t.Parallel()

		var gotPath string
		var gotBody map[string]any
		executor := newChatpdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			_, _ = io.WriteString(w, `{}`)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "chatpdf.delete_sources",
			Input:       map[string]any{"sources": []any{"s1", "s2"}},
			Credentials: chatpdfTestCredentials,
		})
		if err != nil {
			t.Fatalf("delete_sources: %v", err)
		}
		if gotPath != "/sources/delete" {
			t.Fatalf("path = %q", gotPath)
		}
		if !reflect.DeepEqual(gotBody, map[string]any{"sources": []any{"s1", "s2"}}) {
			t.Fatalf("body = %#v", gotBody)
		}
		if !reflect.DeepEqual(out.(map[string]any)["deletedSources"], []string{"s1", "s2"}) {
			t.Fatalf("out = %#v", out)
		}
	})
}

func TestChatpdfInputErrors(t *testing.T) {
	t.Parallel()

	executor := newChatpdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"missing url", "chatpdf.add_source_url", nil},
		{"missing source id", "chatpdf.chat", map[string]any{"messages": []any{map[string]any{"role": "user", "content": "x"}}}},
		{"empty messages", "chatpdf.chat", map[string]any{"sourceId": "s1", "messages": []any{}}},
		{"too many messages", "chatpdf.chat", map[string]any{"sourceId": "s1", "messages": []any{1, 2, 3, 4, 5, 6, 7}}},
		{"empty sources", "chatpdf.delete_sources", map[string]any{"sources": []any{}}},
		{"non-string source", "chatpdf.delete_sources", map[string]any{"sources": []any{float64(1)}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Input: test.input, Credentials: chatpdfTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestChatpdfUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"forbidden", http.StatusForbidden, `{"error":"blocked"}`, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"not found", http.StatusNotFound, `plain`, "invalid_input", http.StatusUnprocessableEntity},
		{"unprocessable", http.StatusUnprocessableEntity, `{"error":"nope"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newChatpdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "chatpdf.add_source_url", Input: map[string]any{"url": "https://example.com/a.pdf"}, Credentials: chatpdfTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestChatpdfResponseErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name     string
		actionID string
		input    map[string]any
		body     string
	}{
		{"add source without id", "chatpdf.add_source_url", map[string]any{"url": "https://example.com/a.pdf"}, `{}`},
		{"add source non-object", "chatpdf.add_source_url", map[string]any{"url": "https://example.com/a.pdf"}, `[]`},
		{"chat without content", "chatpdf.chat", map[string]any{"sourceId": "s1", "messages": []any{map[string]any{"role": "user", "content": "x"}}}, `{"references":[]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newChatpdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Input: test.input, Credentials: chatpdfTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestChatpdfCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newChatpdfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "chatpdf.add_source_url", Input: map[string]any{"url": "https://example.com/a.pdf"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestChatpdfUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewChatpdfExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "chatpdf.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
