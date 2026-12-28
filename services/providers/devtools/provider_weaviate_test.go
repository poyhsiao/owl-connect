package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newWeaviateTestExecutor(t *testing.T, handler http.HandlerFunc) (*weaviateExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWeaviateExecutor()
	executor.client = server.Client()
	return executor, `{"apiKey":"weaviate-secret","baseUrl":"` + server.URL + `"}`
}

func TestWeaviateActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery, gotConsistency string
	executor, credentials := newWeaviateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery, gotConsistency = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery, r.Header.Get("consistency")
		switch {
		case gotPath == "/v1/meta":
			_, _ = w.Write([]byte(`{"version":"1.25","hostname":"cluster.example"}`))
		case gotPath == "/v1/schema":
			_, _ = w.Write([]byte(`{"classes":[{"class":"Article"}],"name":"cluster"}`))
		case strings.HasPrefix(gotPath, "/v1/schema/"):
			_, _ = w.Write([]byte(`{"class":"Article"}`))
		case gotPath == "/v1/objects":
			_, _ = w.Write([]byte(`{"objects":[{"id":"o1"}],"totalResults":42}`))
		case strings.HasPrefix(gotPath, "/v1/objects/"):
			_, _ = w.Write([]byte(`{"id":"o1","class":"Article"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weaviate.get_instance_metadata", Credentials: credentials,
	})
	if err != nil || gotPath != "/v1/meta" || gotAuth != "Bearer weaviate-secret" {
		t.Fatalf("get_instance_metadata: out=%#v err=%v path=%s auth=%s", out, err, gotPath, gotAuth)
	}
	if out.(map[string]any)["meta"].(map[string]any)["version"] != "1.25" {
		t.Fatalf("meta=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weaviate.list_collections", Input: map[string]any{"consistency": true}, Credentials: credentials,
	})
	if err != nil || gotConsistency != "true" || len(out.(map[string]any)["classes"].([]any)) != 1 {
		t.Fatalf("list_collections: out=%#v err=%v consistency=%s", out, err, gotConsistency)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weaviate.get_collection", Input: map[string]any{"className": "Article"}, Credentials: credentials,
	})
	if err != nil || gotPath != "/v1/schema/Article" || out.(map[string]any)["collection"].(map[string]any)["class"] != "Article" {
		t.Fatalf("get_collection: out=%#v err=%v path=%s", out, err, gotPath)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weaviate.list_objects", Input: map[string]any{"className": "Article", "limit": 10, "offset": 0}, Credentials: credentials,
	})
	if err != nil || !strings.Contains(gotQuery, "class=Article") || !strings.Contains(gotQuery, "limit=10") || out.(map[string]any)["totalResults"] != float64(42) {
		t.Fatalf("list_objects: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weaviate.get_object", Input: map[string]any{"className": "Article", "id": "o1", "tenant": "t1"}, Credentials: credentials,
	})
	if err != nil || gotPath != "/v1/objects/Article/o1" || !strings.Contains(gotQuery, "tenant=t1") || out.(map[string]any)["object"].(map[string]any)["id"] != "o1" {
		t.Fatalf("get_object: out=%#v err=%v path=%s query=%s", out, err, gotPath, gotQuery)
	}
}

func TestWeaviateValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor, credentials := newWeaviateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":[{"message":"unauthorized weaviate-secret"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weaviate.get_collection", Input: map[string]any{}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weaviate.list_objects", Input: map[string]any{"className": "Article", "limit": -1}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weaviate.get_instance_metadata", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "weaviate-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, bad := range []string{"", "not-json", `{"apiKey":" "}`, `{"apiKey":"weaviate-secret"}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "weaviate.get_instance_metadata", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weaviate.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
