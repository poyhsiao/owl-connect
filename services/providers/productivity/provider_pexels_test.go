package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pexelsTestCredentials = `{"apiKey":"pexelssecret"}`

func newPexelsTestExecutor(t *testing.T, handler http.HandlerFunc) *pexelsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPexelsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPexelsActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, action, wantPath string
		input                  map[string]any
	}{
		{"search photos", "pexels.search_photos", "/v1/search", map[string]any{"query": "cat"}},
		{"curated photos", "pexels.curated_photos", "/v1/curated", map[string]any{"page": 2}},
		{"get photo", "pexels.get_photo", "/v1/photos/12", map[string]any{"photoId": 12}},
		{"featured collections", "pexels.featured_collections", "/v1/collections/featured", nil},
		{"my collections", "pexels.my_collections", "/v1/collections", nil},
		{"collection media", "pexels.collection_media", "/v1/collections/c1", map[string]any{"collectionId": "c1"}},
		{"search videos", "pexels.search_videos", "/v1/videos/search", map[string]any{"query": "dog"}},
		{"popular videos", "pexels.popular_videos", "/v1/videos/popular", map[string]any{"minWidth": 100}},
		{"get video", "pexels.get_video", "/v1/videos/videos/7", map[string]any{"videoId": 7}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPexelsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if r.Header.Get("Authorization") != "pexelssecret" {
					t.Errorf("authorization = %q", r.Header.Get("Authorization"))
				}
				_, _ = w.Write([]byte(`{"page":1,"per_page":15,"total_results":1,"photos":[],"collections":[],"videos":[],"media":[],"id":1}`))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pexelsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
		})
	}
}

func TestPexelsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPexelsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad pexelssecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pexels.curated_photos", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pexels.search_photos", Credentials: pexelsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pexels.get_photo", Credentials: pexelsTestCredentials, Input: map[string]any{"photoId": "x"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pexels.unknown", Credentials: pexelsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pexels.curated_photos", Credentials: pexelsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "pexelssecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPexelsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pexels.curated_photos", Credentials: pexelsTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
