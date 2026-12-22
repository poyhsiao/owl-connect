package social

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestTwitterWriteActions(t *testing.T) {
	t.Parallel()
	var lastMethod, lastPath, lastAuth string
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastAuth = r.Method, r.URL.Path, r.Header.Get("authorization")
		raw, _ := io.ReadAll(r.Body)
		lastBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &lastBody)
		}
		switch {
		case r.URL.Path == "/2/tweets" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"id":"1","text":"hi","edit_history_tweet_ids":["1"]}}`)
		case r.URL.Path == "/2/tweets/1" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"data":{"deleted":true}}`)
		case r.URL.Path == "/2/users/u1/following" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"following":true}}`)
		case r.URL.Path == "/2/users/u1/following/u2" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"data":{"following":false}}`)
		case r.URL.Path == "/2/users/u1/muting" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"muted":true}}`)
		case r.URL.Path == "/2/lists" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"id":"l1","name":"L","member_count":3,"private":true}}`)
		case r.URL.Path == "/2/lists/l1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":{"id":"l1","name":"L"}}`)
		case r.URL.Path == "/2/lists/l1" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"data":{"deleted":true}}`)
		case r.URL.Path == "/2/users/u1/owned_lists":
			_, _ = io.WriteString(w, `{"data":[{"id":"l1"}],"meta":{"result_count":1}}`)
		case r.URL.Path == "/2/lists/l1/members" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"is_member":true}}`)
		case r.URL.Path == "/2/spaces/s1":
			_, _ = io.WriteString(w, `{"data":{"id":"s1","title":"Space","host_ids":["u1"],"is_ticketed":true,"participant_count":5}}`)
		case r.URL.Path == "/2/dm_conversations" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"dm_conversation_id":"c1","dm_event_id":"e1"}}`)
		case r.URL.Path == "/2/compliance/jobs" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"data":{"id":"j1","type":"tweets","status":"created","resumable":true}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &twitterExecutor{client: server.Client(), apiURL: server.URL + "/2"}
	credentials := `{"appBearerToken":"app","userAccessToken":"user"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "twitter.creation_of_a_post",
		Input: map[string]any{
			"text": "hi", "mediaMediaIds": []any{"m1"}, "pollOptions": []any{"a", "b"},
			"pollDurationMinutes": float64(5), "replyInReplyToTweetId": "9",
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/2/tweets" || lastAuth != "Bearer user" {
		t.Fatalf("request = %s %s auth=%q", lastMethod, lastPath, lastAuth)
	}
	poll := lastBody["poll"].(map[string]any)
	if lastBody["text"] != "hi" || len(lastBody["media"].(map[string]any)) != 1 || poll["duration_minutes"] != float64(5) {
		t.Fatalf("body = %#v", lastBody)
	}
	if ids := out.(map[string]any)["editHistoryTweetIds"].([]any); len(ids) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.follow_user", Input: map[string]any{"userId": "u1", "targetUserId": "u2"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["following"] != true {
		t.Fatalf("follow = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.mute_user", Input: map[string]any{"userId": "u1", "targetUserId": "u2"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["muted"] != true {
		t.Fatalf("mute = %#v, %v", out, err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.create_list", Input: map[string]any{"name": "L", "private": true}, Credentials: credentials})
	if err != nil {
		t.Fatalf("create list: %v", err)
	}
	list := out.(map[string]any)["list"].(map[string]any)
	if list["id"] != "l1" || list["memberCount"] != float64(3) || list["private"] != true {
		t.Fatalf("list = %#v", list)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.get_user_owned_lists", Input: map[string]any{"userId": "u1"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("owned lists: %v", err)
	}
	if meta := out.(map[string]any)["meta"].(map[string]any); meta["resultCount"] != float64(1) {
		t.Fatalf("meta = %#v", meta)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.add_list_member", Input: map[string]any{"listId": "l1", "userId": "u2"}, Credentials: credentials})
	if err != nil || out.(map[string]any)["isMember"] != true {
		t.Fatalf("add member = %#v, %v", out, err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.get_space_by_id", Input: map[string]any{"id": "s1"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("space: %v", err)
	}
	space := out.(map[string]any)["space"].(map[string]any)
	if space["title"] != "Space" || space["participantCount"] != float64(5) || space["isTicketed"] != true {
		t.Fatalf("space = %#v", space)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "twitter.create_dm_conversation",
		Input: map[string]any{
			"conversationType": "Group", "participantIds": []any{"u1", "u2"},
			"text": "hello", "attachmentMediaIds": []any{"m1"},
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("dm: %v", err)
	}
	if lastBody["conversation_type"] != "Group" || len(lastBody["message"].(map[string]any)["attachments"].([]any)) != 1 {
		t.Fatalf("body = %#v", lastBody)
	}
	if out.(map[string]any)["dmConversationId"] != "c1" || out.(map[string]any)["dmEventId"] != "e1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.create_compliance_job", Input: map[string]any{"type": "tweets", "name": " job "}, Credentials: credentials})
	if err != nil {
		t.Fatalf("compliance: %v", err)
	}
	if lastAuth != "Bearer app" || lastBody["name"] != "job" {
		t.Fatalf("auth = %q body = %#v", lastAuth, lastBody)
	}
	if out.(map[string]any)["job"].(map[string]any)["id"] != "j1" {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "twitter.create_compliance_job", Input: map[string]any{"type": "tweets"}, Credentials: `{"userAccessToken":"user"}`})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
