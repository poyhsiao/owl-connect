package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const outlineTestCredentials = `{"apiKey":"outline-secret"}`

func newOutlineTestExecutor(t *testing.T, handler http.HandlerFunc) *outlineExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOutlineExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOutlineActions(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantBody map[string]any
	}{
		{action: "outline.list_collections", input: map[string]any{"limit": 5, "query": "eng"}, wantPath: "/api/collections.list", wantBody: map[string]any{"limit": float64(5), "query": "eng"}},
		{action: "outline.get_collection", input: map[string]any{"id": "C1"}, wantPath: "/api/collections.info", wantBody: map[string]any{"id": "C1"}},
		{action: "outline.list_collection_documents", input: map[string]any{"id": "C1"}, wantPath: "/api/collections.documents", wantBody: map[string]any{"id": "C1"}},
		{action: "outline.list_documents", input: map[string]any{"collectionId": "C1"}, wantPath: "/api/documents.list", wantBody: map[string]any{"collectionId": "C1"}},
		{action: "outline.search_documents", input: map[string]any{"query": "deploy"}, wantPath: "/api/documents.search", wantBody: map[string]any{"query": "deploy"}},
		{action: "outline.get_document", input: map[string]any{"id": "D1"}, wantPath: "/api/documents.info", wantBody: map[string]any{"id": "D1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newOutlineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer outline-secret" {
					t.Errorf("authorization = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode body: %v", err)
				}
				for key, want := range tc.wantBody {
					if body[key] != want {
						t.Errorf("body[%s] = %v, want %v", key, body[key], want)
					}
				}
				if tc.action == "outline.get_collection" || tc.action == "outline.get_document" {
					_, _ = w.Write([]byte(`{"data":{"id":"1"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[],"pagination":{"offset":0,"limit":25}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: outlineTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestOutlineCustomBaseURL(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	executor := newOutlineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/collections.list" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":[],"pagination":{}}`))
	})
	credentials, _ := json.Marshal(map[string]any{"apiKey": "outline-secret", "baseUrl": executor.baseURL + "/api/"})
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "outline.list_collections", Credentials: string(credentials),
	}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
}

func TestOutlineValidationAndErrors(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")

	executor := newOutlineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"outline-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "outline.list_collections", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "outline.get_collection", Credentials: outlineTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "outline.search_documents", Credentials: outlineTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "outline.get_document", Credentials: outlineTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "outline.list_collections", Credentials: outlineTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "outline-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "outline.unknown", Credentials: outlineTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOutlineTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "outline.list_collections", Credentials: outlineTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
