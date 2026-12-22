package devtools

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestQdrantNormalizesClusterURL(t *testing.T) {
	t.Parallel()
	executor := NewQdrantExecutor()
	tests := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{name: "root", value: "https://abc.cloud.qdrant.io", want: "https://abc.cloud.qdrant.io"},
		{name: "port 6333", value: "https://abc.cloud.qdrant.io:6333", want: "https://abc.cloud.qdrant.io:6333"},
		{name: "http", value: "http://abc.cloud.qdrant.io", wantErr: true},
		{name: "other port", value: "https://abc.cloud.qdrant.io:8080", wantErr: true},
		{name: "path", value: "https://abc.cloud.qdrant.io/foo", wantErr: true},
		{name: "query", value: "https://abc.cloud.qdrant.io?x=1", wantErr: true},
		{name: "root domain", value: "https://cloud.qdrant.io", wantErr: true},
		{name: "suffix trick", value: "https://cloud.qdrant.io.evil.com", wantErr: true},
		{name: "credentials", value: "https://user:pass@abc.cloud.qdrant.io", wantErr: true},
		{name: "empty", value: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := executor.normalizeClusterURL(tt.value)
			if tt.wantErr {
				providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
				return
			}
			if err != nil {
				t.Fatalf("normalizeClusterURL() = %v", err)
			}
			if got.String() != tt.want {
				t.Fatalf("normalized = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestQdrantRequestEnvelope(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	payload := `{"status":{"error":null},"result":{"collections":[]}}`
	var apiKey, path string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("api-key")
		path = r.URL.Path
		w.WriteHeader(status)
		_, _ = io.WriteString(w, payload)
	}))
	executor := &qdrantExecutor{client: server.Client()}
	clusterURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	result, err := executor.request(ctx, clusterURL, "key", "/collections", http.MethodGet, nil, false)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if apiKey != "key" || path != "/collections" {
		t.Fatalf("api-key = %q, path = %q", apiKey, path)
	}
	if record, _ := result.(map[string]any); record["collections"] == nil {
		t.Fatalf("result = %#v", result)
	}

	payload = `{"status":{"error":"boom"}}`
	_, err = executor.request(ctx, clusterURL, "key", "/collections", http.MethodGet, nil, false)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	payload = `{"result":true}`
	status = http.StatusUnauthorized
	_, err = executor.request(ctx, clusterURL, "key", "/collections", http.MethodGet, nil, false)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	_, err = executor.request(ctx, clusterURL, "key", "/collections", http.MethodGet, nil, true)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestQdrantValidatesInput(t *testing.T) {
	t.Parallel()
	executor := NewQdrantExecutor()
	credentials := `{"clusterUrl":"https://abc.cloud.qdrant.io","apiKey":"key"}`
	tests := []struct {
		action string
		input  map[string]any
	}{
		{"qdrant.create_collection", map[string]any{"collectionName": "c", "vectorSize": float64(3), "distance": "L1"}},
		{"qdrant.create_collection", map[string]any{"collectionName": "c", "vectorSize": float64(0), "distance": "Cosine"}},
		{"qdrant.upsert_points", map[string]any{"collectionName": "c", "points": []any{}}},
		{"qdrant.upsert_points", map[string]any{"collectionName": "c", "points": []any{map[string]any{"id": float64(1), "vector": []any{1.0}, "extra": true}}}},
		{"qdrant.query_points", map[string]any{"collectionName": "c", "vector": []any{}}},
		{"qdrant.get_point", map[string]any{"collectionName": "c", "id": "not-a-uuid"}},
	}
	for _, tt := range tests {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tt.action, Input: tt.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}
