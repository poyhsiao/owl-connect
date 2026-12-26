package marketing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const growsurfTestCredentials = `{"apiKey":"gs_live_secret"}`

func newGrowsurfTestExecutor(t *testing.T, handler http.HandlerFunc) *growsurfExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGrowsurfExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestGrowsurfTeamAndCampaigns(t *testing.T) {
	t.Parallel()

	executor := newGrowsurfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gs_live_secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/team":
			_, _ = io.WriteString(w, `{"name":"Acme"}`)
		case "/campaigns":
			_, _ = io.WriteString(w, `{"data":[{"id":"camp_1"}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "growsurf.get_team", Credentials: growsurfTestCredentials,
	})
	if err != nil || out.(map[string]any)["name"] != "Acme" {
		t.Fatalf("get_team = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "growsurf.list_campaigns", Credentials: growsurfTestCredentials,
	})
	if err != nil || out.(map[string]any)["data"] == nil {
		t.Fatalf("list_campaigns = %#v, %v", out, err)
	}
}

func TestGrowsurfParticipantActions(t *testing.T) {
	t.Parallel()

	var seen []string
	var body map[string]any
	executor := newGrowsurfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		_, _ = io.WriteString(w, `{"id":"part_1"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "growsurf.create_participant", Credentials: growsurfTestCredentials,
		Input: map[string]any{"campaignId": "camp 1", "participant": map[string]any{"email": "a@example.com"}},
	})
	if err != nil {
		t.Fatalf("create_participant: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "growsurf.list_participants", Credentials: growsurfTestCredentials,
		Input: map[string]any{"campaignId": "camp+1", "limit": 5, "metadata": map[string]any{"tier": "gold"}},
	})
	if err != nil {
		t.Fatalf("list_participants: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "growsurf.trigger_referral", Credentials: growsurfTestCredentials,
		Input: map[string]any{"campaignId": "camp_1", "participantIdOrEmail": "a@example.com", "delayInDays": 2},
	})
	if err != nil {
		t.Fatalf("trigger_referral: %v", err)
	}
	if len(seen) != 3 || seen[0] != "POST /campaign/camp%201/participant" ||
		seen[1] != "GET /campaign/camp%2B1/participants?limit=5&metadata%5Btier%5D=gold" ||
		seen[2] != "POST /campaign/camp_1/participant/a%40example.com/ref" {
		t.Fatalf("seen = %#v", seen)
	}
	if body["delayInDays"] != float64(2) {
		t.Fatalf("body = %#v", body)
	}
}

func TestGrowsurfValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newGrowsurfTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"code":"RATE_LIMIT","message":"slow down gs_live_secret"}`)
	})

	for _, input := range []map[string]any{
		nil,
		{"campaignId": ".."},
		{"campaignId": "c", "participantIdOrEmail": ""},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "growsurf.delete_participant", Credentials: growsurfTestCredentials, Input: input,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "growsurf.get_team", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "growsurf.get_team", Credentials: growsurfTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "gs_live_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked key: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "growsurf.unknown", Credentials: growsurfTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
