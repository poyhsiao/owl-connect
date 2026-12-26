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

func firefliesTestExecutor(t *testing.T, handler http.HandlerFunc) *firefliesExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &firefliesExecutor{client: server.Client(), baseURL: server.URL}
}

func firefliesExecute(e *firefliesExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"ff-secret"}`,
	})
}

func TestFirefliesExecutorActions(t *testing.T) {
	t.Parallel()
	var auth string
	var bodies []map[string]any
	e := firefliesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		query, _ := body["query"].(string)
		switch {
		case strings.Contains(query, "ListTranscripts"):
			_, _ = w.Write([]byte(`{"data":{"transcripts":[{"id":"t1","title":"Standup"}]}}`))
		case strings.Contains(query, "CreateBite"):
			_, _ = w.Write([]byte(`{"data":{"createBite":{"id":"b1","name":"Clip"}}}`))
		case strings.Contains(query, "CreateAskFredThread"):
			_, _ = w.Write([]byte(`{"data":{"createAskFredThread":{"message":{"id":"m1","text":"Answer"}}}}`))
		case strings.Contains(query, "execute"):
			_, _ = w.Write([]byte(`{"data":{"users":[{"user_id":"u1"}]}}`))
		default:
			_, _ = w.Write([]byte(`{"data":{"user":{"user_id":"u1","email":"kim@example.com"},"transcript":{"id":"t1"},"bite":{"id":"b1"},"createBite":{"id":"b1"},"askfred_thread":{"id":"th1"},"deleteAskFredThread":{"id":"th1"},"setUserRole":{"user_id":"u1"},"updateMeetingPrivacy":{"id":"t1"},"updateMeetingTitle":{"id":"t1"},"deleteTranscript":{"id":"t1"},"createAskFredThread":{"message":{"id":"m1","text":"Answer"}},"continueAskFredThread":{"message":{"id":"m2","text":"More"}}}}`))
		}
	})

	out, err := firefliesExecute(e, "fireflies.get_current_user", nil)
	if err != nil || auth != "Bearer ff-secret" || out.(map[string]any)["user"].(map[string]any)["user_id"] != "u1" {
		t.Fatalf("get_current_user: %v %s %#v", err, auth, out)
	}

	out, err = firefliesExecute(e, "fireflies.list_transcripts", map[string]any{"limit": 10, "title": "Standup"})
	if err != nil || len(out.(map[string]any)["transcripts"].([]any)) != 1 {
		t.Fatalf("list_transcripts: %v %#v", err, out)
	}
	vars := bodies[len(bodies)-1]["variables"].(map[string]any)
	if vars["limit"] != float64(10) || vars["title"] != "Standup" {
		t.Fatalf("variables = %#v", vars)
	}

	out, err = firefliesExecute(e, "fireflies.create_bite", map[string]any{"transcript_id": "t1", "start_time": 1, "end_time": 5})
	if err != nil || out.(map[string]any)["bite"].(map[string]any)["id"] != "b1" {
		t.Fatalf("create_bite: %v %#v", err, out)
	}

	out, err = firefliesExecute(e, "fireflies.create_askfred_thread", map[string]any{"query": "summarize"})
	if err != nil || out.(map[string]any)["message"].(map[string]any)["text"] != "Answer" {
		t.Fatalf("create_askfred_thread: %v %#v", err, out)
	}

	for _, action := range []string{
		"fireflies.list_users", "fireflies.list_channels", "fireflies.list_user_groups",
		"fireflies.get_user", "fireflies.get_transcript", "fireflies.list_bites",
		"fireflies.get_bite", "fireflies.list_ai_app_outputs", "fireflies.list_askfred_threads",
		"fireflies.get_askfred_thread", "fireflies.continue_askfred_thread", "fireflies.delete_askfred_thread",
		"fireflies.set_user_role", "fireflies.update_meeting_channel", "fireflies.update_meeting_privacy",
		"fireflies.update_meeting_title", "fireflies.delete_transcript",
	} {
		input := map[string]any{}
		switch action {
		case "fireflies.get_user":
			input["user_id"] = "u1"
		case "fireflies.get_transcript", "fireflies.get_bite", "fireflies.get_askfred_thread", "fireflies.delete_askfred_thread", "fireflies.delete_transcript":
			input["id"] = "t1"
		case "fireflies.list_bites":
			input["mine"] = true
		case "fireflies.continue_askfred_thread":
			input["thread_id"], input["query"] = "th1", "more"
		case "fireflies.set_user_role":
			input["user_id"], input["role"] = "u1", "admin"
		case "fireflies.update_meeting_channel":
			input["transcript_ids"], input["channel_id"] = []any{"t1"}, "c1"
		case "fireflies.update_meeting_privacy":
			input["id"], input["privacy"] = "t1", "owner"
		case "fireflies.update_meeting_title":
			input["id"], input["title"] = "t1", "New"
		}
		if _, err := firefliesExecute(e, action, input); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}

	out, err = firefliesExecute(e, "fireflies.execute_graphql_query", map[string]any{"query": "query ListUsers { users { user_id } }"})
	if err != nil || out.(map[string]any)["data"] == nil {
		t.Fatalf("execute_graphql_query: %v %#v", err, out)
	}
}

func TestFirefliesExecutorValidation(t *testing.T) {
	t.Parallel()
	e := firefliesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := firefliesExecute(e, "fireflies.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"fireflies.get_user", map[string]any{}},
		{"fireflies.get_transcript", map[string]any{"id": ""}},
		{"fireflies.list_transcripts", map[string]any{"limit": 51}},
		{"fireflies.list_transcripts", map[string]any{"organizer_email": "a@example.com"}},
		{"fireflies.list_bites", map[string]any{}},
		{"fireflies.create_bite", map[string]any{"transcript_id": "t1", "start_time": 5, "end_time": 1}},
		{"fireflies.create_askfred_thread", map[string]any{"query": "hi", "format_mode": "bad"}},
		{"fireflies.set_user_role", map[string]any{"user_id": "u1", "role": "superuser"}},
		{"fireflies.update_meeting_privacy", map[string]any{"id": "t1", "privacy": "bad"}},
		{"fireflies.execute_graphql_query", map[string]any{"query": "mutation DeleteAll { deleteAll }"}},
	} {
		_, err = firefliesExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFirefliesExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := firefliesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"message":"bad ff-secret"}]}`))
	})
	_, err := firefliesExecute(e, "fireflies.get_current_user", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "ff-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := firefliesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = firefliesExecute(e429, "fireflies.get_current_user", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	gqlErr := firefliesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"field not found"}]}`))
	})
	_, err = firefliesExecute(gqlErr, "fireflies.get_current_user", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFirefliesExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := firefliesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "fireflies.get_current_user", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
