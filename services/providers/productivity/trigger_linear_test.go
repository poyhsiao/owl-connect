package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
)

const linearTestTeamID = "11111111-1111-4111-8111-111111111111"
const linearTestStateID = "22222222-2222-4222-8222-222222222222"

func linearTestExecutor(t *testing.T, handler http.HandlerFunc) *LinearTriggerExecutor {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewLinearTriggerExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()
	return executor
}

func linearTestConfig() map[string]any {
	return map[string]any{"teamId": linearTestTeamID, "stateIds": []any{linearTestStateID}}
}

func TestLinearTriggerOptionsSeedPollAndFailures(t *testing.T) {
	ctx := context.Background()
	credentials := `{"apiKey":"lin-token"}`
	config := linearTestConfig()

	executor := linearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "lin-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/graphql" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("content-type", "application/json")
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case strings.Contains(body.Query, "LinearTeams"):
			_, _ = w.Write([]byte(`{"data":{"teams":{"nodes":[{"id":"` + linearTestTeamID + `","name":"Core","key":"CORE"}],"pageInfo":{"hasNextPage":false}}}}`))
		case strings.Contains(body.Query, "LinearStates"):
			_, _ = w.Write([]byte(`{"data":{"team":{"id":"` + linearTestTeamID + `","states":{"nodes":[{"id":"` + linearTestStateID + `","name":"Todo","color":"#123456","position":1}],"pageInfo":{"hasNextPage":false}}}}}`))
		case strings.Contains(body.Query, "LinearTeam("):
			_, _ = w.Write([]byte(`{"data":{"team":{"id":"` + linearTestTeamID + `"}}}`))
		case strings.Contains(body.Query, "LinearIssueChanges"):
			if body.Variables["after"] == "auth-fail" {
				_, _ = w.Write([]byte(`{"errors":[{"extensions":{"code":"UNAUTHENTICATED"}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"team":{"id":"` + linearTestTeamID + `","issues":{
				"nodes":[{"id":"33333333-3333-4333-8333-333333333333","identifier":"CORE-1","title":"Fix poll","url":"https://linear.app/core/issue/CORE-1","createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-02T00:00:00.000Z","state":{"id":"` + linearTestStateID + `","name":"Todo","type":"unstarted"}}],
				"pageInfo":{"hasNextPage":false}
			}}}}`))
		default:
			http.NotFound(w, r)
		}
	})

	options, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "linear.on_issue_changed", Operation: models.TriggerOptions,
		AuthType: models.AuthAPIKey, Credentials: credentials,
		Input: map[string]any{"config": map[string]any{}, "field": "teamId"},
	})
	if err != nil {
		t.Fatalf("options teamId: %v", err)
	}
	choices := options.([]map[string]any)
	if len(choices) != 1 || choices[0]["label"] != "Core (CORE)" {
		t.Fatalf("team options = %+v", choices)
	}
	states, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "linear.on_issue_changed", Operation: models.TriggerOptions,
		AuthType: models.AuthAPIKey, Credentials: credentials,
		Input: map[string]any{"config": config, "field": "stateIds"},
	})
	if err != nil {
		t.Fatalf("options stateIds: %v", err)
	}
	if len(states.([]map[string]any)) != 1 || states.([]map[string]any)[0]["color"] != "#123456" {
		t.Fatalf("state options = %+v", states)
	}

	call := func(checkpoint any) (any, error) {
		return executor.Execute(ctx, contract.TriggerExecuteRequest{
			TriggerID: "linear.on_issue_changed", Operation: models.TriggerRead,
			AuthType: models.AuthAPIKey, Credentials: credentials,
			Input: map[string]any{"config": config, "checkpoint": checkpoint},
		})
	}
	seed, err := call(nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedCP := seed.(map[string]any)["checkpoint"].(map[string]any)
	if seedCP["startedAt"] != seedCP["since"] || len(seed.(map[string]any)["events"].([]any)) != 0 {
		t.Fatalf("seed = %+v", seed)
	}

	seedCP = map[string]any{"startedAt": "2026-01-01T00:00:00.000Z", "since": "2026-01-01T00:00:00.000Z"}
	read, err := call(seedCP)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	events := read.(map[string]any)["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("events = %+v", events)
	}
	payload := events[0].(map[string]any)["payload"].(map[string]any)
	if payload["identifier"] != "CORE-1" || payload["state"].(map[string]any)["name"] != "Todo" {
		t.Fatalf("payload = %+v", payload)
	}

	oauth := linearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer oauth-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"team":{"id":"` + linearTestTeamID + `"}}}`))
	})
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "linear.on_issue_changed", Operation: models.TriggerRead,
		Credentials: `{"apiKey":"lin-token"}`,
		Input:       map[string]any{"config": config, "checkpoint": seedCP},
	}); err != nil {
		t.Fatalf("legacy apiKey read: %v", err)
	}

	if _, err := oauth.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "linear.on_issue_changed", Operation: models.TriggerRead,
		AuthType: models.AuthOAuth2, Credentials: `{"accessToken":"oauth-token"}`,
		Input: map[string]any{"config": config},
	}); err != nil {
		t.Fatalf("oauth read: %v", err)
	}

	if _, err := call(map[string]any{"startedAt": "bad", "since": "bad"}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("invalid checkpoint err = %v", err)
	}
	badConfig := map[string]any{"teamId": "not-a-uuid", "stateIds": []any{}}
	if _, err := executor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID: "linear.on_issue_changed", Operation: models.TriggerRead,
		AuthType: models.AuthAPIKey, Credentials: credentials,
		Input: map[string]any{"config": badConfig},
	}); err == nil || !triggerPollIsPermanent(err) {
		t.Fatalf("invalid config err = %v", err)
	}
	if _, err := call(map[string]any{
		"startedAt": "2026-01-01T00:00:00.000Z", "since": "2026-01-01T00:00:00.000Z",
		"until": "2026-01-02T00:00:00.000Z", "after": "auth-fail",
	}); err == nil || !triggerPollIsConnection(err) {
		t.Fatalf("auth error err = %v", err)
	}
}
