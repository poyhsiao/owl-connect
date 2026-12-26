package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ragieTestCredentials = `{"apiKey":"ragie-secret"}`

func newRagieTestExecutor(t *testing.T, handler http.HandlerFunc) *ragieExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRagieExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRagieActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantHeader map[string]string
		wantBody   map[string]any
	}{
		{
			action: "ragie.retrieve", input: map[string]any{"query": "hello", "topK": 5, "rerank": true, "partition": "docs"},
			wantMethod: http.MethodPost, wantPath: "/retrievals",
			wantBody: map[string]any{"query": "hello", "top_k": float64(5), "rerank": true, "partition": "docs"},
		},
		{
			action: "ragie.list_documents", input: map[string]any{"cursor": "c1", "pageSize": 10, "partition": "docs"},
			wantPath: "/documents", wantQuery: map[string]string{"cursor": "c1", "page_size": "10"},
			wantHeader: map[string]string{"partition": "docs"},
		},
		{
			action: "ragie.get_document", input: map[string]any{"documentId": "d/1", "partition": "docs"},
			wantPath: "/documents/d%2F1", wantHeader: map[string]string{"partition": "docs"},
		},
		{
			action: "ragie.create_document_raw", input: map[string]any{"data": "text", "name": "raw.txt", "externalId": "e1"},
			wantMethod: http.MethodPost, wantPath: "/documents/raw",
			wantBody: map[string]any{"data": "text", "name": "raw.txt", "external_id": "e1"},
		},
		{
			action: "ragie.create_document_from_url", input: map[string]any{"url": "https://a/doc.pdf", "mode": "fast"},
			wantMethod: http.MethodPost, wantPath: "/documents/url",
			wantBody: map[string]any{"url": "https://a/doc.pdf", "mode": "fast"},
		},
		{
			action: "ragie.patch_document_metadata", input: map[string]any{"documentId": "d1", "metadata": map[string]any{"a": "b"}, "async": true},
			wantMethod: http.MethodPatch, wantPath: "/documents/d1/metadata",
			wantBody: map[string]any{"metadata": map[string]any{"a": "b"}, "async": true},
		},
		{
			action: "ragie.get_document_content", input: map[string]any{"documentId": "d1", "download": true, "range": "bytes=0-9", "mediaType": "text/plain"},
			wantPath:   "/documents/d1/content",
			wantQuery:  map[string]string{"media_type": "text/plain", "download": "true"},
			wantHeader: map[string]string{"range": "bytes=0-9"},
		},
		{
			action: "ragie.get_document_summary", input: map[string]any{"documentId": "d1"},
			wantPath: "/documents/d1/summary",
		},
		{
			action: "ragie.get_document_chunks", input: map[string]any{"documentId": "d1", "cursor": "c1", "pageSize": 5, "startIndex": 0, "endIndex": 2},
			wantPath:  "/documents/d1/chunks",
			wantQuery: map[string]string{"cursor": "c1", "page_size": "5", "start_index": "0", "end_index": "2"},
		},
		{
			action: "ragie.delete_document", input: map[string]any{"documentId": "d1", "async": true},
			wantMethod: http.MethodDelete, wantPath: "/documents/d1",
			wantQuery: map[string]string{"async": "true"},
		},
		{
			action: "ragie.list_partitions", input: map[string]any{"pageSize": 20},
			wantPath: "/partitions", wantQuery: map[string]string{"page_size": "20"},
		},
		{
			action: "ragie.get_partition", input: map[string]any{"partitionId": "p1"},
			wantPath: "/partitions/p1",
		},
		{
			action: "ragie.create_partition", input: map[string]any{"name": "docs", "contextAware": true, "pagesHostedLimitMax": 100},
			wantMethod: http.MethodPost, wantPath: "/partitions",
			wantBody: map[string]any{"name": "docs", "context_aware": true, "pages_hosted_limit_max": float64(100)},
		},
		{
			action: "ragie.update_partition", input: map[string]any{"partitionId": "p1", "description": "updated"},
			wantMethod: http.MethodPatch, wantPath: "/partitions/p1",
			wantBody: map[string]any{"description": "updated"},
		},
		{
			action: "ragie.set_partition_limits", input: map[string]any{"partitionId": "p1", "mediaHostedLimitMax": 50},
			wantMethod: http.MethodPut, wantPath: "/partitions/p1/limits",
			wantBody: map[string]any{"media_hosted_limit_max": float64(50)},
		},
		{
			action: "ragie.delete_partition", input: map[string]any{"partitionId": "p1", "asyncDeletion": true},
			wantMethod: http.MethodDelete, wantPath: "/partitions/p1",
			wantQuery: map[string]string{"async_deletion": "true"},
		},
		{
			action: "ragie.list_connection_source_types", wantPath: "/connections/source-type",
		},
		{
			action: "ragie.list_connections", input: map[string]any{"filter": "enabled", "partition": "docs"},
			wantPath: "/connections", wantQuery: map[string]string{"filter": "enabled"},
			wantHeader: map[string]string{"partition": "docs"},
		},
		{
			action: "ragie.create_oauth_redirect_url", input: map[string]any{"redirectUri": "https://app/cb", "sourceType": "gdrive"},
			wantMethod: http.MethodPost, wantPath: "/connections/oauth",
			wantBody: map[string]any{"redirect_uri": "https://app/cb", "source_type": "gdrive"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRagieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath := r.URL.Path
				if strings.Contains(tc.wantPath, "%") {
					gotPath = r.URL.EscapedPath()
				}
				if r.Method != method || gotPath != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, gotPath, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer ragie-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				for key, want := range tc.wantHeader {
					if got := r.Header.Get(key); got != want {
						t.Errorf("header[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if !reflect.DeepEqual(body[key], want) {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"id":"d1","name":"doc","status":"pending","document_id":"d1","summary":"ok","scored_chunks":[{"id":"c1","text":"hi","document_id":"d1","document_name":"doc"}],"documents":[],"chunks":[],"partitions":[],"connections":[],"connectors":[],"pagination":{"next_cursor":null,"total_count":0},"url":"https://oauth/cb","status_message":"done","message":"deleted"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: ragieTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.action == "ragie.retrieve" {
				if _, ok := object["scoredChunks"].([]any); !ok {
					t.Fatalf("scoredChunks = %v, want array", object["scoredChunks"])
				}
			}
		})
	}
}

func TestRagieValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRagieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"ragie-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ragie.list_documents", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ragie.retrieve", Credentials: ragieTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ragie.patch_document_metadata", Credentials: ragieTestCredentials, Input: map[string]any{"documentId": "d1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ragie.create_partition", Credentials: ragieTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ragie.get_document_content", Credentials: ragieTestCredentials, Input: map[string]any{"documentId": "d1", "download": "yes"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ragie.list_documents", Credentials: ragieTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ragie-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ragie.unknown", Credentials: ragieTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newRagieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ragie.list_documents", Credentials: ragieTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
