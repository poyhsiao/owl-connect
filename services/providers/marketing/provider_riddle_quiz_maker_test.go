package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const riddleTestCredentials = `{"apiKey":"riddle-secret"}`

func newRiddleTestExecutor(t *testing.T, handler http.HandlerFunc) *riddleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRiddleQuizMakerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRiddleQuizMakerActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "riddle_quiz_maker.list_riddles", input: map[string]any{"page": float64(1)}, wantMethod: http.MethodPost, wantPath: "riddle/list", wantBody: map[string]any{"page": float64(1)}},
		{action: "riddle_quiz_maker.get_riddle", input: map[string]any{"riddleUuid": "rid1"}, wantPath: "riddle/rid1"},
		{action: "riddle_quiz_maker.rename_riddle", input: map[string]any{"riddleUuid": "rid1", "title": "New"}, wantPath: "riddle/rename/rid1", wantBody: map[string]any{"title": "New"}},
		{action: "riddle_quiz_maker.publish_riddle", input: map[string]any{"riddleUuid": "rid1"}, wantMethod: http.MethodPost, wantPath: "riddle/publish/rid1"},
		{action: "riddle_quiz_maker.unpublish_riddle", input: map[string]any{"riddleUuid": "rid1"}, wantMethod: http.MethodPost, wantPath: "riddle/unpublish/rid1"},
		{action: "riddle_quiz_maker.get_embed_code", input: map[string]any{"riddleUuid": "rid1"}, wantPath: "riddle/embed-code/rid1"},
		{action: "riddle_quiz_maker.list_projects", input: map[string]any{"page": float64(2)}, wantPath: "project/list", wantQuery: map[string]string{"page": "2"}},
		{action: "riddle_quiz_maker.get_project", input: map[string]any{"projectId": "p1"}, wantPath: "project/p1"},
		{action: "riddle_quiz_maker.list_tags", input: map[string]any{"project": "p1"}, wantMethod: http.MethodPost, wantPath: "tag/list", wantBody: map[string]any{"project": "p1"}},
		{action: "riddle_quiz_maker.list_riddle_tags", input: map[string]any{"riddleUuid": "rid1"}, wantPath: "tag/riddle/list/rid1"},
		{action: "riddle_quiz_maker.add_riddle_tag", input: map[string]any{"riddleUuid": "rid1", "name": "vip"}, wantPath: "tag/riddle/rid1", wantBody: map[string]any{"name": "vip"}},
		{action: "riddle_quiz_maker.remove_riddle_tag", input: map[string]any{"riddleUuid": "rid1", "tagId": "t1"}, wantMethod: http.MethodDelete, wantPath: "tag/riddle/rid1/t1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRiddleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != "/"+tc.wantPath {
					t.Errorf("request = %s %s, want %s /%s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer riddle-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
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
				data := any(map[string]any{"id": "rid1"})
				if tc.action == "riddle_quiz_maker.get_embed_code" {
					data = "<iframe></iframe>"
				}
				if strings.Contains(tc.action, "list_") {
					data = []any{}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data, "pagination": map[string]any{}})
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: riddleTestCredentials, Input: tc.input,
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

func TestRiddleQuizMakerValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRiddleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"riddle-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "riddle_quiz_maker.list_projects", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "riddle_quiz_maker.get_riddle", Credentials: riddleTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "riddle_quiz_maker.add_riddle_tag", Credentials: riddleTestCredentials, Input: map[string]any{"riddleUuid": "rid1", "id": "1", "name": "vip"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "riddle_quiz_maker.list_projects", Credentials: riddleTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "riddle-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "riddle_quiz_maker.unknown", Credentials: riddleTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
