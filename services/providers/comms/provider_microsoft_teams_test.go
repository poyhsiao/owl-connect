package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const microsoft_teamsTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newMicrosoftTeamsTestExecutor(t *testing.T, handler http.HandlerFunc) *MicrosoftTeamsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMicrosoftTeamsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestMicrosoftTeamsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "microsoft_teams.get_channel", input: map[string]any{"channelId": "sample", "teamId": "sample"}},
		{action: "microsoft_teams.get_current_user", input: map[string]any{}},
		{action: "microsoft_teams.reply_to_channel_message", input: map[string]any{"body": map[string]any{"x": "y"}, "channelId": "sample", "messageId": "sample", "teamId": "sample"}},
		{action: "microsoft_teams.send_channel_message", input: map[string]any{"body": map[string]any{"x": "y"}, "channelId": "sample", "teamId": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newMicrosoftTeamsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: microsoft_teamsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestMicrosoftTeamsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newMicrosoftTeamsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_teams.get_channel", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_teams.get_channel", Credentials: microsoft_teamsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_teams" + ".unknown", Credentials: microsoft_teamsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newMicrosoftTeamsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_teams.get_channel", Credentials: microsoft_teamsTestCredentials, Input: map[string]any{"channelId": "sample", "teamId": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newMicrosoftTeamsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "microsoft_teams.get_channel", Credentials: microsoft_teamsTestCredentials, Input: map[string]any{"channelId": "sample", "teamId": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
