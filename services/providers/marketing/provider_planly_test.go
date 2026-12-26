package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const planlyTestCredentials = `{"apiKey":"planly-secret"}`

func newPlanlyTestExecutor(t *testing.T, handler http.HandlerFunc) *planlyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlanlyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlanlyActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{"planly.list_teams", map[string]any{}, "/teams/list"},
		{"planly.list_channels", map[string]any{"team_id": "t1"}, "/v2/channels/list"},
		{"planly.import_media", map[string]any{"teamId": "t1", "url": "https://example.com/a.png"}, "/v2/media/import-from-url"},
		{"planly.list_media", map[string]any{"teamId": "t1"}, "/v2/media/list"},
		{"planly.delete_media", map[string]any{"ids": []any{"m1"}}, "/v2/media/delete"},
		{"planly.create_schedules", map[string]any{"schedules": []any{map[string]any{"text": "hi"}}}, "/v2/schedules/create"},
		{"planly.list_schedules", map[string]any{"teamId": "t1"}, "/v2/schedules/list"},
		{"planly.list_pinterest_boards", map[string]any{"channelId": "c1"}, "/v2/pinterest/get-board-list/c1"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPlanlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath || r.Header.Get("authorization") != "Bearer planly-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(`{"data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: planlyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)["data"]; !ok {
				t.Fatalf("out = %v", out)
			}
		})
	}
}

func TestPlanlyErrors(t *testing.T) {
	t.Parallel()
	executor := newPlanlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad planly-secret"}}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "planly.list_teams", Credentials: planlyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "planly-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "planly.list_teams"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "planly.list_pinterest_boards", Credentials: planlyTestCredentials, Input: map[string]any{"channelId": ".."},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "planly.unknown", Credentials: planlyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
