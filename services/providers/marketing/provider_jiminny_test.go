package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jiminnyTestCredentials = `{"apiKey":"secret"}`

func newJiminnyTestExecutor(t *testing.T, handler http.HandlerFunc) *JiminnyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &JiminnyExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJiminnyActions(t *testing.T) {
	t.Parallel()

	executor := newJiminnyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		switch r.URL.Path {
		case "/me":
			_, _ = w.Write([]byte(`{"id":"org-1","name":"Acme"}`))
		case "/getUsers":
			_, _ = w.Write([]byte(`{"data":[{"id":"u1"}],"links":{}}`))
		case "/getActivities":
			if r.URL.Query().Get("fromDate") != "2026-01-01" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"results":[{"id":"a1"}],"metadata":{"total":1}}`))
		case "/getActivity", "/getAiScorecard":
			_, _ = w.Write([]byte(`{"id":"a1"}`))
		case "/getTranscription", "/getQuestions":
			_, _ = w.Write([]byte(`[{"text":"hello"}]`))
		case "/getTriggers":
			_, _ = w.Write([]byte(`[{"id":"t1"}]`))
		case "/getActionItems":
			_, _ = w.Write([]byte(`{"actionItems":[{"text":"follow up"}]}`))
		case "/getSummary":
			if r.URL.Query().Get("activityId") == "pending" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"summary is being generated"}`))
				return
			}
			_, _ = w.Write([]byte(`{"summary":{"text":"ok"}}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"jiminny.get_current_organization", nil, "organization"},
		{"jiminny.list_users", nil, "users"},
		{"jiminny.list_activities", map[string]any{"fromDate": "2026-01-01"}, "activities"},
		{"jiminny.get_activity", map[string]any{"activityId": "a1"}, "activity"},
		{"jiminny.get_transcription", map[string]any{"activityId": "a1"}, "segments"},
		{"jiminny.get_summary", map[string]any{"activityId": "a1"}, "summary"},
		{"jiminny.get_action_items", map[string]any{"activityId": "a1"}, "actionItems"},
		{"jiminny.get_ai_scorecard", map[string]any{"activityId": "a1"}, "aiScorecard"},
		{"jiminny.list_topic_triggers", nil, "topicTriggers"},
		{"jiminny.list_questions", map[string]any{"activityId": "a1"}, "questions"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: jiminnyTestCredentials, Input: test.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if out.(map[string]any)[test.key] == nil {
			t.Fatalf("%s = %#v", test.action, out)
		}
	}
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jiminny.get_summary", Credentials: jiminnyTestCredentials,
		Input: map[string]any{"activityId": "pending"},
	})
	if err != nil || out.(map[string]any)["summaryStatus"] != "generating" {
		t.Fatalf("pending summary = %#v, %v", out, err)
	}
}

func TestJiminnyValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJiminnyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"rejected secret"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "jiminny.list_ai_scorecards", Credentials: jiminnyTestCredentials},
		{ActionID: "jiminny.list_listens", Credentials: jiminnyTestCredentials, Input: map[string]any{"fromDate": "2026-01-01"}},
		{ActionID: "jiminny.list_activities", Credentials: jiminnyTestCredentials, Input: map[string]any{"status": "bogus"}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`, `{"apiKey":"secret","region":"apac"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jiminny.get_current_organization", Credentials: credentials,
		})
		if credentials == `{"apiKey":"secret","region":"apac"}` {
			providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jiminny.get_current_organization", Credentials: jiminnyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jiminny.unknown", Credentials: jiminnyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
