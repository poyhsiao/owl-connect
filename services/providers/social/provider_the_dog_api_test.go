package social

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const theDogAPITestCredentials = `{"apiKey":"dog-secret"}`

func newTheDogAPITestExecutor(t *testing.T, handler http.HandlerFunc) *theDogAPIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTheDogAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTheDogAPIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
		response   string
		wantKey    string
	}{
		{action: "the_dog_api.search_images", input: map[string]any{"limit": float64(2)}, wantPath: "/images/search", wantQuery: map[string]string{"limit": "2"}, response: `[{"id":"i1"}]`, wantKey: "images"},
		{action: "the_dog_api.get_image", input: map[string]any{"imageId": "i1"}, wantPath: "/images/i1", response: `{"id":"i1"}`, wantKey: "image"},
		{action: "the_dog_api.list_breeds", wantPath: "/breeds", response: `[{"id":"b1"}]`, wantKey: "breeds"},
		{action: "the_dog_api.search_breeds", input: map[string]any{"query": "lab"}, wantPath: "/breeds/search", wantQuery: map[string]string{"q": "lab"}, response: `[{"id":"b1"}]`, wantKey: "breeds"},
		{action: "the_dog_api.get_breed", input: map[string]any{"breedId": "b1"}, wantPath: "/breeds/b1", response: `{"id":"b1"}`, wantKey: "breed"},
		{action: "the_dog_api.list_favourites", wantPath: "/favourites", response: `[]`, wantKey: "favourites"},
		{action: "the_dog_api.create_favourite", input: map[string]any{"imageId": "i1"}, wantMethod: http.MethodPost, wantPath: "/favourites", wantBody: map[string]any{"image_id": "i1"}, response: `{"id":1}`, wantKey: "result"},
		{action: "the_dog_api.delete_favourite", input: map[string]any{"favouriteId": "f1"}, wantMethod: http.MethodDelete, wantPath: "/favourites/f1", response: `{}`, wantKey: "result"},
		{action: "the_dog_api.list_votes", wantPath: "/votes", response: `[]`, wantKey: "votes"},
		{action: "the_dog_api.create_vote", input: map[string]any{"imageId": "i1", "value": float64(1)}, wantMethod: http.MethodPost, wantPath: "/votes", wantBody: map[string]any{"image_id": "i1", "value": float64(1)}, response: `{"id":2}`, wantKey: "result"},
		{action: "the_dog_api.delete_vote", input: map[string]any{"voteId": "v1"}, wantMethod: http.MethodDelete, wantPath: "/votes/v1", response: `{}`, wantKey: "result"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTheDogAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "dog-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					_ = json.NewDecoder(r.Body).Decode(&body)
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: theDogAPITestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, out)
			}
		})
	}
}

func TestTheDogAPIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTheDogAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"dog-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_dog_api.get_image", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_dog_api.create_favourite", Credentials: theDogAPITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_dog_api.get_image", Credentials: theDogAPITestCredentials, Input: map[string]any{"imageId": "i1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "dog-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_dog_api.unknown", Credentials: theDogAPITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
