package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestGongActions(t *testing.T) {
	t.Parallel()
	apiStatus := http.StatusOK
	var lastMethod, lastPath, lastQuery, lastAuth, lastBody string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery, lastAuth = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if apiStatus != http.StatusOK {
			w.WriteHeader(apiStatus)
			_, _ = io.WriteString(w, `{"errors":["upstream secret denied"]}`)
			return
		}
		switch {
		case r.URL.Path == "/v2/users" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"users":[{"id":"1","emailAddress":"a@b.c"}]}`)
		case r.URL.Path == "/v2/users/42":
			_, _ = io.WriteString(w, `{"user":{"id":"42"}}`)
		case r.URL.Path == "/v2/calls" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"calls":[{"id":"c1"}]}`)
		case r.URL.Path == "/v2/calls/7":
			_, _ = io.WriteString(w, `{"call":{"id":"7"}}`)
		case r.URL.Path == "/v2/calls/transcript":
			_, _ = io.WriteString(w, `{"callTranscripts":[]}`)
		case r.URL.Path == "/v2/call-outcomes":
			_, _ = io.WriteString(w, `{"outcomes":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	executor := &gongExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"apiBaseUrl":"https://api.gong.io","accessKey":"key","accessKeySecret":"secret"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "gong.list_users", Input: map[string]any{"cursor": "c", "includeAvatars": true}, Credentials: credentials,
	})
	if err != nil || out.(map[string]any)["users"].([]any)[0].(map[string]any)["id"] != "1" {
		t.Fatalf("list_users = %#v, %v", out, err)
	}
	if lastMethod != http.MethodGet || lastPath != "/v2/users" || lastQuery != "cursor=c&includeAvatars=true" {
		t.Fatalf("list_users request = %s %s?%s", lastMethod, lastPath, lastQuery)
	}
	if lastAuth != "Basic a2V5OnNlY3JldA==" {
		t.Fatalf("auth = %q", lastAuth)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gong.get_user", Input: map[string]any{"userId": "42"}, Credentials: credentials})
	if err != nil || lastPath != "/v2/users/42" || out.(map[string]any)["user"].(map[string]any)["id"] != "42" {
		t.Fatalf("get_user = %#v, %v (%s)", out, err, lastPath)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "gong.list_calls", Input: map[string]any{"fromDateTime": "2024-01-01", "workspaceId": "w1"}, Credentials: credentials,
	})
	if err != nil || lastPath != "/v2/calls" || lastQuery != "fromDateTime=2024-01-01&workspaceId=w1" {
		t.Fatalf("list_calls = %#v, %v (%s?%s)", out, err, lastPath, lastQuery)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gong.get_call", Input: map[string]any{"callId": "7"}, Credentials: credentials})
	if err != nil || lastPath != "/v2/calls/7" || out.(map[string]any)["call"].(map[string]any)["id"] != "7" {
		t.Fatalf("get_call = %#v, %v", out, err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "gong.get_call_transcripts",
		Input:       map[string]any{"cursor": "c2", "callIds": []any{"7"}, "fromDateTime": "2024-01-01"},
		Credentials: credentials,
	})
	if err != nil || lastMethod != http.MethodPost || lastPath != "/v2/calls/transcript" {
		t.Fatalf("get_call_transcripts = %#v, %v", out, err)
	}
	var sent map[string]any
	_ = json.Unmarshal([]byte(lastBody), &sent)
	if sent["cursor"] != "c2" || sent["filter"].(map[string]any)["fromDateTime"] != "2024-01-01" {
		t.Fatalf("transcript body = %#v", sent)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gong.list_call_outcomes", Credentials: credentials})
	if err != nil || lastPath != "/v2/call-outcomes" || out.(map[string]any)["outcomes"] == nil {
		t.Fatalf("list_call_outcomes = %#v, %v", out, err)
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gong.get_user", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gong.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, bad := range []string{"", "not-json", `{"accessKey":"k"}`, `{"accessKeySecret":"s"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gong.list_users", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		apiStatus = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gong.list_users", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked on status %d: %v", test.status, err)
		}
	}
}
