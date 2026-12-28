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

const trelloTestCredential = `{"apiKey":"trello-key","apiToken":"trello-token"}`

func newTrelloTestExecutor(t *testing.T, handler http.HandlerFunc) *trelloExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &trelloExecutor{client: server.Client(), baseURL: server.URL}
}

func TestTrelloActions(t *testing.T) {
	t.Parallel()

	executor := newTrelloTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "trello-key" || r.URL.Query().Get("token") != "trello-token" {
			t.Errorf("auth query = %v", r.URL.Query())
		}
		switch {
		case r.URL.Path == "/members/me" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"m1","username":"alice"}`))
		case r.URL.Path == "/boards/b1/cards/visible" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[{"id":"c1","name":"Task"}]`))
		case r.URL.Path == "/cards" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["idList"] != "l1" || body["name"] != "New" {
				t.Errorf("create card body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"id":"c2","name":"New"}`))
		case r.URL.Path == "/cards/c1/actions/comments" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":"a1","type":"commentCard"}`))
		case r.URL.Path == "/search" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[{"id":"c1"}]`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "trello.get_member", Credentials: trelloTestCredential,
	})
	if err != nil || out.(map[string]any)["member"].(map[string]any)["username"] != "alice" {
		t.Fatalf("get_member = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "trello.list_board_cards", Credentials: trelloTestCredential,
		Input: map[string]any{"boardId": "b1"},
	})
	if err != nil || len(out.(map[string]any)["cards"].([]any)) != 1 {
		t.Fatalf("list_board_cards = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "trello.create_card", Credentials: trelloTestCredential,
		Input: map[string]any{"listId": "l1", "name": "New"},
	})
	if err != nil || out.(map[string]any)["card"].(map[string]any)["id"] != "c2" {
		t.Fatalf("create_card = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "trello.add_card_comment", Credentials: trelloTestCredential,
		Input: map[string]any{"cardId": "c1", "text": "hi"},
	})
	if err != nil || out.(map[string]any)["action"].(map[string]any)["id"] != "a1" {
		t.Fatalf("add_card_comment = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "trello.search", Credentials: trelloTestCredential,
		Input: map[string]any{"query": "task"},
	})
	if err != nil || len(out.(map[string]any)["results"].([]any)) != 1 {
		t.Fatalf("search = %#v, %v", out, err)
	}
}

func TestTrelloErrors(t *testing.T) {
	t.Parallel()

	executor := newTrelloTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid token trello-token"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "trello.get_member", Credentials: trelloTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "trello-token") || strings.Contains(err.Error(), "trello-key") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credential := range []string{``, `not-json`, `{"apiKey":"k"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "trello.get_member", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "trello.get_card", Credentials: trelloTestCredential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trello.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
