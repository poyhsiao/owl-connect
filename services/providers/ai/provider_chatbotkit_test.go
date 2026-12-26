package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const chatbotkitTestCredentials = `{"apiKey":"test-key"}`

func newChatbotkitTestExecutor(t *testing.T, handler http.HandlerFunc) *chatbotkitExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChatbotkitExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestChatbotkitActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		actionID    string
		input       map[string]any
		method      string
		path        string
		escapedPath string
		query       map[string]string
		body        map[string]any
	}{
		{"fetch usage", "chatbotkit.fetch_usage", nil, http.MethodGet, "/usage/fetch", "", nil, nil},
		{
			"list bots", "chatbotkit.list_bots",
			map[string]any{"take": float64(5), "cursor": "c1", "order": "desc", "meta": map[string]any{"env": "prod"}},
			http.MethodGet, "/bot/list", "", map[string]string{"take": "5", "cursor": "c1", "order": "desc", "meta[env]": "prod"}, nil,
		},
		{"fetch bot", "chatbotkit.fetch_bot", map[string]any{"botId": "b 1"}, http.MethodGet, "/bot/b 1/fetch", "/bot/b%201/fetch", nil, nil},
		{"create bot", "chatbotkit.create_bot", map[string]any{"name": "Bot", "model": "m1"}, http.MethodPost, "/bot/create", "", nil, map[string]any{"name": "Bot", "model": "m1"}},
		{"update bot", "chatbotkit.update_bot", map[string]any{"botId": "b1", "name": "New"}, http.MethodPost, "/bot/b1/update", "", nil, map[string]any{"name": "New"}},
		{"list conversations", "chatbotkit.list_conversations", map[string]any{}, http.MethodGet, "/conversation/list", "", nil, nil},
		{"fetch conversation", "chatbotkit.fetch_conversation", map[string]any{"conversationId": "c1"}, http.MethodGet, "/conversation/c1/fetch", "", nil, nil},
		{"create conversation", "chatbotkit.create_conversation", map[string]any{"botId": "b1"}, http.MethodPost, "/conversation/create", "", nil, map[string]any{"botId": "b1"}},
		{
			"list conversation messages", "chatbotkit.list_conversation_messages",
			map[string]any{"conversationId": "c1", "take": float64(2)},
			http.MethodGet, "/conversation/c1/message/list", "", map[string]string{"take": "2"}, nil,
		},
		{"create conversation message", "chatbotkit.create_conversation_message", map[string]any{"conversationId": "c1", "text": "hi"}, http.MethodPost, "/conversation/c1/message/create", "", nil, map[string]any{"text": "hi"}},
		{"complete conversation", "chatbotkit.complete_conversation", map[string]any{"conversationId": "c1", "text": "hi"}, http.MethodPost, "/conversation/c1/complete", "", nil, map[string]any{"text": "hi"}},
		{"list datasets", "chatbotkit.list_datasets", nil, http.MethodGet, "/dataset/list", "", nil, nil},
		{"fetch dataset", "chatbotkit.fetch_dataset", map[string]any{"datasetId": "d1"}, http.MethodGet, "/dataset/d1/fetch", "", nil, nil},
		{"create dataset", "chatbotkit.create_dataset", map[string]any{"name": "Docs"}, http.MethodPost, "/dataset/create", "", nil, map[string]any{"name": "Docs"}},
		{"update dataset", "chatbotkit.update_dataset", map[string]any{"datasetId": "d1", "name": "Docs 2"}, http.MethodPost, "/dataset/d1/update", "", nil, map[string]any{"name": "Docs 2"}},
		{"list dataset records", "chatbotkit.list_dataset_records", map[string]any{"datasetId": "d1"}, http.MethodGet, "/dataset/d1/record/list", "", nil, nil},
		{"create dataset record", "chatbotkit.create_dataset_record", map[string]any{"datasetId": "d1", "content": "x"}, http.MethodPost, "/dataset/d1/record/create", "", nil, map[string]any{"content": "x"}},
		{"search dataset", "chatbotkit.search_dataset", map[string]any{"datasetId": "d1", "query": "x"}, http.MethodPost, "/dataset/d1/search", "", nil, map[string]any{"query": "x"}},
		{"list files", "chatbotkit.list_files", nil, http.MethodGet, "/file/list", "", nil, nil},
		{"fetch file", "chatbotkit.fetch_file", map[string]any{"fileId": "f1"}, http.MethodGet, "/file/f1/fetch", "", nil, nil},
		{"create file", "chatbotkit.create_file", map[string]any{"name": "a.txt"}, http.MethodPost, "/file/create", "", nil, map[string]any{"name": "a.txt"}},
		{"upload file", "chatbotkit.upload_file", map[string]any{"fileId": "f1", "mode": "text", "text": "hello"}, http.MethodPost, "/file/f1/upload", "", nil, map[string]any{"mode": "text", "text": "hello"}},
		{"download file", "chatbotkit.download_file", map[string]any{"fileId": "f1"}, http.MethodGet, "/file/f1/download", "", nil, nil},
		{"sync file", "chatbotkit.sync_file", map[string]any{"fileId": "f1"}, http.MethodPost, "/file/f1/sync", "", nil, map[string]any{}},
		{"list dataset files", "chatbotkit.list_dataset_files", map[string]any{"datasetId": "d1", "order": "asc"}, http.MethodGet, "/dataset/d1/file/list", "", map[string]string{"order": "asc"}, nil},
		{"attach dataset file", "chatbotkit.attach_dataset_file", map[string]any{"datasetId": "d1", "fileId": "f1", "type": "source"}, http.MethodPost, "/dataset/d1/file/f1/attach", "", nil, map[string]any{"type": "source"}},
		{"detach dataset file", "chatbotkit.detach_dataset_file", map[string]any{"datasetId": "d1", "fileId": "f1", "deleteRecords": true}, http.MethodPost, "/dataset/d1/file/f1/detach", "", nil, map[string]any{"deleteRecords": true}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var gotMethod, gotPath, gotEscaped, gotAuthorization string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newChatbotkitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotEscaped = r.Method, r.URL.Path, r.URL.EscapedPath()
				gotAuthorization, gotQuery = r.Header.Get("authorization"), r.URL.Query()
				gotBody = nil
				if r.Body != nil {
					_ = json.NewDecoder(r.Body).Decode(&gotBody)
				}
				_, _ = io.WriteString(w, `{"ok":true}`)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.actionID,
				Input:       test.input,
				Credentials: chatbotkitTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.actionID, err)
			}
			if gotMethod != test.method || gotPath != test.path {
				t.Fatalf("request = %s %s, want %s %s", gotMethod, gotPath, test.method, test.path)
			}
			if test.escapedPath != "" && gotEscaped != test.escapedPath {
				t.Fatalf("escaped path = %q, want %q", gotEscaped, test.escapedPath)
			}
			if gotAuthorization != "Bearer test-key" {
				t.Fatalf("authorization = %q", gotAuthorization)
			}
			for name, want := range test.query {
				if got := gotQuery.Get(name); got != want {
					t.Errorf("query %s = %q, want %q", name, got, want)
				}
			}
			if test.query == nil && len(gotQuery) != 0 {
				t.Errorf("query = %v, want none", gotQuery)
			}
			if test.body != nil && !reflect.DeepEqual(gotBody, test.body) {
				t.Errorf("body = %#v, want %#v", gotBody, test.body)
			}
			if payload, ok := out.(map[string]any); !ok || payload["ok"] != true {
				t.Errorf("output = %#v", out)
			}
		})
	}
}

func TestChatbotkitInputErrors(t *testing.T) {
	t.Parallel()

	executor := newChatbotkitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"missing fetch id", "chatbotkit.fetch_bot", nil},
		{"blank update id", "chatbotkit.update_bot", map[string]any{"botId": " "}},
		{"missing attach file", "chatbotkit.attach_dataset_file", map[string]any{"datasetId": "d1", "type": "source"}},
		{"non-positive take", "chatbotkit.list_bots", map[string]any{"take": float64(0)}},
		{"bad order", "chatbotkit.list_files", map[string]any{"order": "up"}},
		{"bad meta", "chatbotkit.list_datasets", map[string]any{"meta": map[string]any{"env": float64(1)}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Input: test.input, Credentials: chatbotkitTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestChatbotkitUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"forbidden", http.StatusForbidden, `{"error":"blocked"}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"message":"bad input"}`, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newChatbotkitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "chatbotkit.fetch_usage", Credentials: chatbotkitTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestChatbotkitErrorRedactsKey(t *testing.T) {
	t.Parallel()

	executor := newChatbotkitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"rejected test-key"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "chatbotkit.fetch_usage", Credentials: chatbotkitTestCredentials,
	})
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) {
		t.Fatalf("error = %v, want a contract.RuntimeError", err)
	}
	if strings.Contains(runtimeError.Message, "test-key") {
		t.Fatalf("message leaks the key: %q", runtimeError.Message)
	}
}

func TestChatbotkitCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newChatbotkitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "chatbotkit.fetch_usage", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestChatbotkitUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewChatbotkitExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "chatbotkit.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
