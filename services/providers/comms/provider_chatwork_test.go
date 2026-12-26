package comms

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newChatworkTestExecutor(t *testing.T, handler http.HandlerFunc) *chatworkExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)

	return &chatworkExecutor{client: server.Client(), baseURL: server.URL}
}

func TestChatworkActions(t *testing.T) {
	t.Parallel()

	var lastMethod, lastPath, lastQuery, lastForm string
	executor := newChatworkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.Path, r.URL.RawQuery
		_ = r.ParseForm()
		lastForm = r.PostForm.Encode()
		if r.Header.Get("X-ChatWorkToken") != "secret" {
			t.Errorf("token = %q", r.Header.Get("X-ChatWorkToken"))
		}
		switch r.URL.Path {
		case "/me":
			_, _ = io.WriteString(w, `{"account_id":123,"name":"Alice","room_id":5}`)
		case "/contacts":
			_, _ = io.WriteString(w, `[{"account_id":1}]`)
		case "/rooms":
			_, _ = io.WriteString(w, `[{"room_id":5}]`)
		case "/rooms/5":
			_, _ = io.WriteString(w, `{"room_id":5,"name":"Team"}`)
		case "/rooms/5/members":
			_, _ = io.WriteString(w, `[{"account_id":1}]`)
		case "/rooms/5/messages":
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"message_id":"99"}`)
				return
			}
			_, _ = io.WriteString(w, `[{"message_id":"1","body":"hi"}]`)
		case "/rooms/5/messages/1":
			_, _ = io.WriteString(w, `{"message_id":"1","body":"updated"}`)
		case "/my/tasks":
			_, _ = io.WriteString(w, `[{"task_id":7}]`)
		case "/rooms/5/tasks":
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"task_ids":[8,9]}`)
				return
			}
			_, _ = io.WriteString(w, `[{"task_id":7}]`)
		case "/rooms/5/tasks/7":
			_, _ = io.WriteString(w, `{"task_id":7,"body":"task"}`)
		case "/rooms/5/tasks/7/status":
			_, _ = io.WriteString(w, `{"task_id":7}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	credentials := `{"apiKey":"secret"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_me", Credentials: credentials})
	if err != nil {
		t.Fatalf("get_me: %v", err)
	}
	if out.(map[string]any)["profile"].(map[string]any)["name"] != "Alice" {
		t.Fatalf("get_me = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_contacts", Credentials: credentials})
	if err != nil || len(out.(map[string]any)["contacts"].([]any)) != 1 {
		t.Fatalf("get_contacts = %#v, %v", out, err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.list_rooms", Credentials: credentials}); err != nil {
		t.Fatalf("list_rooms: %v", err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_room", Input: map[string]any{"roomId": float64(5)}, Credentials: credentials}); err != nil {
		t.Fatalf("get_room: %v", err)
	}
	if lastPath != "/rooms/5" {
		t.Fatalf("get_room path = %q", lastPath)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.list_room_members", Input: map[string]any{"roomId": float64(5)}, Credentials: credentials}); err != nil {
		t.Fatalf("list_room_members: %v", err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.list_room_messages", Input: map[string]any{"roomId": float64(5), "force": true}, Credentials: credentials}); err != nil {
		t.Fatalf("list_room_messages: %v", err)
	}
	if lastQuery != "force=1" {
		t.Fatalf("messages query = %q", lastQuery)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_message", Input: map[string]any{"roomId": float64(5), "messageId": "1"}, Credentials: credentials}); err != nil {
		t.Fatalf("get_message: %v", err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chatwork.post_message",
		Input:       map[string]any{"roomId": float64(5), "body": "hello", "selfUnread": true},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("post_message: %v", err)
	}
	if lastMethod != http.MethodPost || lastForm != "body=hello&self_unread=1" || out.(map[string]any)["messageId"] != "99" {
		t.Fatalf("post_message = %s %q %#v", lastMethod, lastForm, out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.update_message", Input: map[string]any{"roomId": float64(5), "messageId": "1", "body": "updated"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["messageId"] != "1" {
		t.Fatalf("update_message = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.delete_message", Input: map[string]any{"roomId": float64(5), "messageId": "1"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["messageId"] != "1" {
		t.Fatalf("delete_message = %#v, %v", out, err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.list_my_tasks", Input: map[string]any{"assignedByAccountId": float64(2), "status": "open"}, Credentials: credentials}); err != nil {
		t.Fatalf("list_my_tasks: %v", err)
	}
	if lastQuery != "assigned_by_account_id=2&status=open" {
		t.Fatalf("my tasks query = %q", lastQuery)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.list_room_tasks", Input: map[string]any{"roomId": float64(5), "accountId": float64(3)}, Credentials: credentials}); err != nil {
		t.Fatalf("list_room_tasks: %v", err)
	}
	if lastQuery != "account_id=3" {
		t.Fatalf("room tasks query = %q", lastQuery)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_task", Input: map[string]any{"roomId": float64(5), "taskId": float64(7)}, Credentials: credentials}); err != nil {
		t.Fatalf("get_task: %v", err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chatwork.create_task",
		Input:       map[string]any{"roomId": float64(5), "body": "do it", "assigneeAccountIds": []any{float64(1), float64(2)}, "limitTime": float64(1700000000)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_task: %v", err)
	}
	if lastForm != "body=do+it&limit=1700000000&limit_type=time&to_ids=1%2C2" {
		t.Fatalf("create task form = %q", lastForm)
	}
	taskIDs := out.(map[string]any)["taskIds"].([]any)
	if len(taskIDs) != 2 || taskIDs[0] != 8 || taskIDs[1] != 9 {
		t.Fatalf("task ids = %#v", taskIDs)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.update_task_status", Input: map[string]any{"roomId": float64(5), "taskId": float64(7)}, Credentials: credentials})
	if err != nil || out.(map[string]any)["taskId"] != 7 {
		t.Fatalf("update_task_status = %#v, %v", out, err)
	}
	if lastForm != "body=open" {
		t.Fatalf("status form = %q", lastForm)
	}

	identity, err := executor.QueryIdentity(ctx, credentials)
	if err != nil || identity != "chatwork:123" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
}

func TestChatworkErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := `{"ok":true}`
	executor := newChatworkTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"errors":["upstream said no"]}`)
			return
		}
		_, _ = io.WriteString(w, body)
	})
	ctx := context.Background()
	credentials := `{"apiKey":"secret"}`

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"chatwork.get_room", map[string]any{}},
		{"chatwork.get_room", map[string]any{"roomId": float64(0)}},
		{"chatwork.get_message", map[string]any{"roomId": float64(5)}},
		{"chatwork.post_message", map[string]any{"roomId": float64(5)}},
		{"chatwork.create_task", map[string]any{"roomId": float64(5), "body": "task"}},
		{"chatwork.update_task_status", map[string]any{"roomId": float64(5)}},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: test.action, Input: test.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, credential := range []string{"", "not-json", `{"token":"secret"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_me", Credentials: credential})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "provider_error"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusInternalServerError, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
	} {
		status = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_me", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	body = `not json`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_me", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	body = `[]`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_me", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	body = `{}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatwork.get_contacts", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestChatworkIdentityRejectsCredential(t *testing.T) {
	t.Parallel()

	executor := newChatworkTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"errors":["bad token"]}`)
	})

	_, err := executor.QueryIdentity(context.Background(), `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
