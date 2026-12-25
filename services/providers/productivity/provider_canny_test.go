package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func cannyTestExecutor(t *testing.T, handler http.HandlerFunc) *cannyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCannyExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func cannyExecute(executor *cannyExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestCannyExecutorListBoards(t *testing.T) {
	t.Parallel()
	executor := cannyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/boards/list" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["apiKey"] != "secret" {
			t.Errorf("apiKey = %#v", body["apiKey"])
		}
		_, _ = io.WriteString(w, `{"boards":[{"id":"b1","name":"Board"}]}`)
	})

	out, err := cannyExecute(executor, "canny.list_boards", nil, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	boards, _ := result["boards"].([]any)
	if len(boards) != 1 {
		t.Fatalf("boards = %#v", result["boards"])
	}
}

func TestCannyExecutorCreatePost(t *testing.T) {
	t.Parallel()
	executor := cannyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["boardID"] != "b1" || body["title"] != "T" || body["details"] != "D" || body["authorID"] != "u1" {
			t.Errorf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"id":"p1","url":"https://canny.io/p/p1"}`)
	})

	out, err := cannyExecute(executor, "canny.create_post", map[string]any{
		"boardID": "b1", "title": "T", "details": "D", "authorID": "u1",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	post, _ := result["post"].(map[string]any)
	if post["id"] != "p1" || post["url"] != "https://canny.io/p/p1" {
		t.Fatalf("post = %#v", post)
	}
}

func TestCannyExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := cannyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"canny.retrieve_board", map[string]any{}},
		{"canny.retrieve_user", map[string]any{}},
		{"canny.retrieve_user", map[string]any{"id": "a", "email": "b"}},
		{"canny.create_or_update_user", map[string]any{"name": "N"}},
		{"canny.create_or_update_user", map[string]any{"id": "a"}},
		{"canny.update_post", map[string]any{"postID": "p1"}},
		{"canny.create_comment", map[string]any{"postID": "p1", "authorID": "u1"}},
	} {
		_, err := cannyExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := cannyExecute(executor, "canny.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCannyExecutorUpstreamError(t *testing.T) {
	t.Parallel()
	executor := cannyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"upstream down"}`)
	})

	_, err := cannyExecute(executor, "canny.list_users", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestCannyExecutorCredentialError(t *testing.T) {
	t.Parallel()
	executor := cannyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", `{}`, `{"apiKey":""}`, `not-json`} {
		_, err := cannyExecute(executor, "canny.list_boards", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
