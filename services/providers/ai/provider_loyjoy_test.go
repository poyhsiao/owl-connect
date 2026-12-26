package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func loyjoyTestExecutor(t *testing.T, handler http.HandlerFunc) *loyjoyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLoyjoyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLoyjoyExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := loyjoyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/processes":
			_, _ = io.WriteString(w, `{"processes":[{"id":"p1"}]}`)
		case "/processes/p1":
			_, _ = io.WriteString(w, `{"id":"p1","name":"Demo"}`)
		case "/processes/start/p1":
			_, _ = io.WriteString(w, `{"variables":{"a":1}}`)
		case "/views":
			_, _ = io.WriteString(w, `{"views":[{"id":"v1"}]}`)
		case "/views/v1":
			_, _ = io.WriteString(w, `{"id":"v1"}`)
		case "/chunks/search":
			_, _ = io.WriteString(w, `[{"text":"hit"}]`)
		case "/completions/p1":
			_, _ = io.WriteString(w, `{"text":"hello"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"loyjoy.list_processes", nil, "processes"},
		{"loyjoy.get_process", map[string]any{"processId": "p1"}, "process"},
		{"loyjoy.start_process", map[string]any{"processId": "p1", "variables": map[string]any{"a": 1}}, "variables"},
		{"loyjoy.list_views", nil, "views"},
		{"loyjoy.get_view", map[string]any{"viewId": "v1"}, "view"},
		{"loyjoy.search_chunks", map[string]any{"query": "hello", "maxChunks": 3}, "chunks"},
		{"loyjoy.create_completion", map[string]any{"processId": "p1", "text": "hi"}, "text"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.key]; !ok {
			t.Fatalf("%s output = %#v, missing %s", test.action, out, test.key)
		}
	}
	want := "GET /processes,GET /processes/p1,POST /processes/start/p1,GET /views,GET /views/v1,POST /chunks/search,POST /completions/p1"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v", calls)
	}
}

func TestLoyjoyExecutorValidation(t *testing.T) {
	t.Parallel()
	executor := loyjoyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "loyjoy.list_processes", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"loyjoy.get_process", nil},
		{"loyjoy.start_process", nil},
		{"loyjoy.create_completion", map[string]any{"processId": "p1"}},
		{"loyjoy.search_chunks", nil},
		{"loyjoy.get_view", nil},
		{"loyjoy.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if test.action == "loyjoy.unknown" {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestLoyjoyExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := loyjoyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"too many requests for secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "loyjoy.list_processes", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
