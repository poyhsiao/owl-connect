package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const replicateTestCredentials = `{"apiKey":"replicate-secret"}`

func newReplicateTestExecutor(t *testing.T, handler http.HandlerFunc) *replicateExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewReplicateExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestReplicateActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "replicate.get_account", wantPath: "/v1/account"},
		{action: "replicate.list_models", input: map[string]any{"sortBy": "created_at", "sortDirection": "desc"}, wantPath: "/v1/models", wantQuery: map[string]string{"sort_by": "created_at", "sort_direction": "desc"}},
		{action: "replicate.get_model", input: map[string]any{"owner": "meta", "model": "llama"}, wantPath: "/v1/models/meta/llama"},
		{action: "replicate.list_model_versions", input: map[string]any{"owner": "meta", "model": "llama"}, wantPath: "/v1/models/meta/llama/versions"},
		{action: "replicate.get_model_version", input: map[string]any{"owner": "meta", "model": "llama", "versionId": "v1"}, wantPath: "/v1/models/meta/llama/versions/v1"},
		{action: "replicate.list_collections", wantPath: "/v1/collections"},
		{action: "replicate.get_collection", input: map[string]any{"collectionSlug": "featured"}, wantPath: "/v1/collections/featured"},
		{action: "replicate.create_prediction", input: map[string]any{"version": "v1", "input": map[string]any{"prompt": "hi"}, "waitSeconds": float64(5)}, wantMethod: http.MethodPost, wantPath: "/v1/predictions", wantBody: map[string]any{"version": "v1"}},
		{action: "replicate.get_prediction", input: map[string]any{"predictionId": "p1"}, wantPath: "/v1/predictions/p1"},
		{action: "replicate.list_predictions", input: map[string]any{"createdAfter": "2026-01-01"}, wantPath: "/v1/predictions", wantQuery: map[string]string{"created_after": "2026-01-01"}},
		{action: "replicate.cancel_prediction", input: map[string]any{"predictionId": "p1"}, wantMethod: http.MethodPost, wantPath: "/v1/predictions/p1/cancel"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newReplicateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer replicate-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.action == "replicate.create_prediction" && r.Header.Get("Prefer") != "wait=5" {
					t.Errorf("Prefer = %q", r.Header.Get("Prefer"))
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				if strings.Contains(tc.action, "list_") {
					_, _ = w.Write([]byte(`{"results":[],"next":null,"previous":null}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"p1"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: replicateTestCredentials, Input: tc.input,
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

func TestReplicateValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newReplicateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"replicate-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "replicate.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "replicate.get_prediction", Credentials: replicateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "replicate.create_prediction", Credentials: replicateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "replicate.get_account", Credentials: replicateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "replicate-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "replicate.unknown", Credentials: replicateTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
