package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func getnoteTestExecutor(t *testing.T, handler http.HandlerFunc) *getnoteExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGetnoteExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGetnoteActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gn-key","clientId":"client-1"}`

	t.Run("list and get notes", func(t *testing.T) {
		t.Parallel()
		var paths, auth, clientID []string
		executor := getnoteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			auth = append(auth, r.Header.Get("authorization"))
			clientID = append(clientID, r.Header.Get("x-client-id"))
			_, _ = w.Write([]byte(`{"success":true,"data":{"notes":[{"note_id":"n1","title":"Hello"}],"has_more":true,"cursor":2,"note":{"note_id":"n1","title":"Hello"},"tags":[{"tag_id":"t1","name":"work"}]}}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getnote.list_notes", Credentials: credentials, Input: map[string]any{"cursor": "c1"},
		})
		if err != nil {
			t.Fatalf("list_notes: %v", err)
		}
		if len(out.(map[string]any)["notes"].([]any)) != 1 || auth[0] != "gn-key" || clientID[0] != "client-1" {
			t.Fatalf("out = %#v auth=%v client=%v", out, auth, clientID)
		}
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getnote.get_note", Credentials: credentials, Input: map[string]any{"noteId": "n1"},
		})
		if err != nil {
			t.Fatalf("get_note: %v", err)
		}
		if out.(map[string]any)["note"].(map[string]any)["title"] != "Hello" {
			t.Fatalf("note = %#v", out)
		}
		if paths[0] != "/open/api/v1/resource/note/list" || paths[1] != "/open/api/v1/resource/note/detail" {
			t.Fatalf("paths = %v", paths)
		}
	})

	t.Run("note mutations and search", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := getnoteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			_, _ = w.Write([]byte(`{"success":true,"data":{"note_id":"n1","share_url":"https://biji.com/s/1","results":[]}}`))
		})
		for _, tc := range []struct {
			action, path string
			input        map[string]any
		}{
			{"getnote.update_note", "/open/api/v1/resource/note/update", map[string]any{"noteId": "n1", "title": "New"}},
			{"getnote.delete_note", "/open/api/v1/resource/note/delete", map[string]any{"noteId": "n1"}},
			{"getnote.share_note", "/open/api/v1/resource/note/sharing", map[string]any{"noteId": "n1"}},
			{"getnote.add_note_tags", "/open/api/v1/resource/note/tags/add", map[string]any{"noteId": "n1", "tags": []any{"work"}}},
			{"getnote.remove_note_tag", "/open/api/v1/resource/note/tags/delete", map[string]any{"noteId": "n1", "tagId": "t1"}},
			{"getnote.search_notes", "/open/api/v1/resource/recall", map[string]any{"query": "hello"}},
			{"getnote.search_notes", "/open/api/v1/resource/recall/knowledge", map[string]any{"query": "hello", "topicId": "topic-1"}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if !seen[tc.path] {
				t.Fatalf("%s did not call %s", tc.action, tc.path)
			}
		}
	})

	t.Run("knowledge base actions", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := getnoteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			_, _ = w.Write([]byte(`{"success":true,"data":{"topics":[{"topic_id":"t1","name":"Work"}],"total":1}}`))
		})
		for _, tc := range []struct {
			action, path string
			input        map[string]any
		}{
			{"getnote.list_knowledge_bases", "/open/api/v1/resource/knowledge/list", map[string]any{}},
			{"getnote.list_subscribed_knowledge_bases", "/open/api/v1/resource/knowledge/subscribe/list", map[string]any{}},
			{"getnote.create_knowledge_base", "/open/api/v1/resource/knowledge/create", map[string]any{"name": "Work"}},
			{"getnote.list_knowledge_base_notes", "/open/api/v1/resource/knowledge/notes", map[string]any{"topicId": "t1"}},
			{"getnote.add_notes_to_knowledge_base", "/open/api/v1/resource/knowledge/note/batch-add", map[string]any{"topicId": "t1", "noteIds": []any{"n1"}}},
			{"getnote.remove_notes_from_knowledge_base", "/open/api/v1/resource/knowledge/note/remove", map[string]any{"topicId": "t1", "noteIds": []any{"n1"}}},
			{"getnote.list_knowledge_base_bloggers", "/open/api/v1/resource/knowledge/bloggers", map[string]any{"topicId": "t1"}},
			{"getnote.list_blogger_contents", "/open/api/v1/resource/knowledge/blogger/contents", map[string]any{"topicId": "t1", "followId": "f1"}},
			{"getnote.get_blogger_content", "/open/api/v1/resource/knowledge/blogger/content/detail", map[string]any{"topicId": "t1", "postId": "p1"}},
			{"getnote.list_knowledge_base_lives", "/open/api/v1/resource/knowledge/lives", map[string]any{"topicId": "t1"}},
			{"getnote.get_live_detail", "/open/api/v1/resource/knowledge/live/detail", map[string]any{"topicId": "t1", "liveId": "l1"}},
			{"getnote.follow_live", "/open/api/v1/resource/knowledge/live/follow", map[string]any{"topicId": "t1", "link": "https://live.example"}},
			{"getnote.get_save_task", "/open/api/v1/resource/note/task/progress", map[string]any{"taskId": "task-1"}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if !seen[tc.path] {
				t.Fatalf("%s did not call %s (seen %v)", tc.action, tc.path, seen)
			}
		}
	})
}

func TestGetnoteErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gn-key","clientId":"client-1"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGetnoteExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"getnote.get_note", map[string]any{}},
			{"getnote.update_note", map[string]any{"noteId": "n1"}},
			{"getnote.delete_note", map[string]any{}},
			{"getnote.search_notes", map[string]any{}},
			{"getnote.create_knowledge_base", map[string]any{}},
			{"getnote.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "getnote.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGetnoteExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`, `{"apiKey":"gn-key"}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "getnote.list_notes", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := getnoteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"success":false,"error":{"message":"slow down gn-key"}}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getnote.list_notes", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "gn-key") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := getnoteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"error":{"message":"bad key"}}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getnote.list_notes", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
