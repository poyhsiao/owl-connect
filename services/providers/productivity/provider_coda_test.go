package productivity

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

const codaTestCredentials = `{"apiKey":"coda_secret"}`

func newCodaTestExecutor(t *testing.T, handler http.HandlerFunc) *CodaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCodaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCodaReadAndWriteActions(t *testing.T) {
	t.Parallel()

	type captured struct {
		method, uri, auth string
		body              map[string]any
	}
	var calls []captured
	executor := newCodaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, captured{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), body})
		switch {
		case r.URL.Path == "/whoami":
			_, _ = io.WriteString(w, `{"name":"Ada","login":"ada"}`)
		case strings.HasSuffix(r.URL.Path, "/pages") && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"requestId":"req_1","id":"page_1"}`)
		case strings.HasSuffix(r.URL.Path, "/rows") && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"requestId":"req_2","addedRowIds":["row_1"]}`)
		case strings.HasSuffix(r.URL.Path, "/rows"):
			_, _ = io.WriteString(w, `{"items":[{"id":"r1"}],"nextPageToken":"tok_2","nextPageLink":null,"nextSyncToken":null}`)
		case strings.HasPrefix(r.URL.Path, "/mutationStatus/"):
			_, _ = io.WriteString(w, `{"completed":true,"warning":null}`)
		case r.Method == http.MethodGet && (strings.HasSuffix(r.URL.Path, "/docs") ||
			strings.HasSuffix(r.URL.Path, "/pages") || strings.HasSuffix(r.URL.Path, "/tables") ||
			strings.HasSuffix(r.URL.Path, "/columns")):
			_, _ = io.WriteString(w, `{"items":[{"id":"item_1"}],"nextPageToken":null}`)
		default:
			_, _ = io.WriteString(w, `{"id":"d1","name":"Doc"}`)
		}
	})

	cases := []struct {
		actionID string
		input    map[string]any
		method   string
		uri      string
		key      string
	}{
		{"coda.get_current_user", nil, http.MethodGet, "/whoami", "user"},
		{"coda.list_docs", map[string]any{"limit": float64(5), "isOwner": true}, http.MethodGet, "/docs?isOwner=true&limit=5", "items"},
		{"coda.get_doc", map[string]any{"docId": "d1"}, http.MethodGet, "/docs/d1", "doc"},
		{"coda.list_pages", map[string]any{"docId": "d1"}, http.MethodGet, "/docs/d1/pages", "items"},
		{"coda.create_page", map[string]any{"docId": "d1", "name": "New"}, http.MethodPost, "/docs/d1/pages", "requestId"},
		{"coda.list_tables", map[string]any{"docId": "d1", "tableTypes": []any{"table", "view"}}, http.MethodGet, "/docs/d1/tables?tableTypes=table%2Cview", "items"},
		{"coda.get_table", map[string]any{"docId": "d1", "tableIdOrName": "Tasks"}, http.MethodGet, "/docs/d1/tables/Tasks", "table"},
		{"coda.list_columns", map[string]any{"docId": "d1", "tableIdOrName": "Tasks", "visibleOnly": true}, http.MethodGet, "/docs/d1/tables/Tasks/columns?visibleOnly=true", "items"},
		{"coda.list_rows", map[string]any{"docId": "d1", "tableIdOrName": "Tasks"}, http.MethodGet, "/docs/d1/tables/Tasks/rows", "items"},
		{"coda.upsert_rows", map[string]any{"docId": "d1", "tableIdOrName": "Tasks", "rows": []any{map[string]any{"cells": []any{map[string]any{"column": "Name", "value": "Buy"}}}}}, http.MethodPost, "/docs/d1/tables/Tasks/rows", "requestId"},
		{"coda.get_mutation_status", map[string]any{"requestId": "req_2"}, http.MethodGet, "/mutationStatus/req_2", "completed"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: codaTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s output = %#v", tc.actionID, out)
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("calls = %d, want %d", len(calls), len(cases))
	}
	for i, tc := range cases {
		if calls[i].method != tc.method || calls[i].uri != tc.uri || calls[i].auth != "Bearer coda_secret" {
			t.Fatalf("call %d (%s) = %s %s auth %q", i, tc.actionID, calls[i].method, calls[i].uri, calls[i].auth)
		}
	}
	rowInput := calls[9].body["rows"].([]any)[0].(map[string]any)
	if rowInput["cells"].([]any)[0].(map[string]any)["column"] != "Name" {
		t.Fatalf("upsert body = %#v", calls[9].body)
	}
}

func TestCodaErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCodaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/docs/missing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"doc not found"}`)
		case "/whoami":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad coda_secret"}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"too many"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "coda.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coda.get_doc", Input: map[string]any{}, Credentials: codaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coda.list_docs", Input: map[string]any{"limit": float64(0)}, Credentials: codaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coda.get_doc", Input: map[string]any{"docId": "missing"}, Credentials: codaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coda.get_current_user", Credentials: codaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "coda_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coda.list_docs", Credentials: codaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
