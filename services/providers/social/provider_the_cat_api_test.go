package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const theCatAPITestCredentials = `{"apiKey":"cat-secret"}`

func newTheCatAPITestExecutor(t *testing.T, handler http.HandlerFunc) *theCatAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTheCatAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTheCatAPIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		response  string
		wantKey   string
	}{
		{action: "the_cat_api.search_images", input: map[string]any{"limit": float64(2)}, wantPath: "/images/search", wantQuery: map[string]string{"limit": "2"}, response: `[{"id":"i1","url":"https://example.com/i1.jpg"}]`, wantKey: "images"},
		{action: "the_cat_api.get_image", input: map[string]any{"imageId": "i1"}, wantPath: "/images/i1", response: `{"id":"i1","url":"https://example.com/i1.jpg"}`, wantKey: "image"},
		{action: "the_cat_api.list_breeds", input: map[string]any{"page": float64(1)}, wantPath: "/breeds", wantQuery: map[string]string{"page": "1"}, response: `[{"id":"b1","name":"Siamese"}]`, wantKey: "breeds"},
		{action: "the_cat_api.search_breeds", input: map[string]any{"query": "Sia"}, wantPath: "/breeds/search", wantQuery: map[string]string{"q": "Sia"}, response: `[{"id":"b1","name":"Siamese"}]`, wantKey: "breeds"},
		{action: "the_cat_api.get_breed", input: map[string]any{"breedId": "b1"}, wantPath: "/breeds/b1", response: `{"id":"b1","name":"Siamese"}`, wantKey: "breed"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTheCatAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "cat-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: theCatAPITestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := object[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, object)
			}
		})
	}
}

func TestTheCatAPIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTheCatAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"cat-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_cat_api.get_breed", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_cat_api.get_image", Credentials: theCatAPITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_cat_api.get_breed", Credentials: theCatAPITestCredentials, Input: map[string]any{"breedId": "b1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "cat-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_cat_api.unknown", Credentials: theCatAPITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
