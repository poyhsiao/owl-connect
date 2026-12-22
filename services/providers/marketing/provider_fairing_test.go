package marketing

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const fairingTestCredentials = `{"apiKey":"secret"}`

func newFairingTestExecutor(t *testing.T, handler http.HandlerFunc) *FairingExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &FairingExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestFairingListResponses(t *testing.T) {
	t.Parallel()

	var query map[string][]string
	executor := newFairingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/responses" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "secret" {
			t.Errorf("Authorization = %q, want %q", got, "secret")
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[{"id":"resp_1","email":"a@example.com"},{"id":"resp_2","email":null}],"next":"https://app.fairing.co/api/responses?page=2","prev":null}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "fairing.list_responses",
		Credentials: fairingTestCredentials,
		Input: map[string]any{
			"starting_after":  "resp_0",
			"inserted_at_min": "2026-01-01T00:00:00Z",
			"sort":            "inserted_at_desc",
			"limit":           float64(50),
			"question_id":     7,
		},
	})
	if err != nil {
		t.Fatalf("list_responses: %v", err)
	}

	for name, want := range map[string]string{
		"starting_after":  "resp_0",
		"inserted_at_min": "2026-01-01T00:00:00Z",
		"sort":            "inserted_at_desc",
		"limit":           "50",
		"question_id":     "7",
	} {
		if got := query[name]; len(got) != 1 || got[0] != want {
			t.Errorf("query %s = %v, want %q", name, got, want)
		}
	}
	for _, name := range []string{"ending_before", "updated_at_min", "updated_at_max", "inserted_at_max"} {
		if _, ok := query[name]; ok {
			t.Errorf("query contains %s = %v, want it omitted", name, query[name])
		}
	}

	record := out.(map[string]any)
	responses := record["responses"].([]any)
	if len(responses) != 2 {
		t.Fatalf("responses = %#v", responses)
	}
	if first := responses[0].(map[string]any); first["id"] != "resp_1" {
		t.Errorf("first response = %#v", first)
	}
	if record["next"] != "https://app.fairing.co/api/responses?page=2" || record["prev"] != nil {
		t.Errorf("pagination = next %#v, prev %#v", record["next"], record["prev"])
	}
}

func TestFairingRejectsConflictingCursors(t *testing.T) {
	t.Parallel()

	executor := newFairingTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("conflicting cursors must not reach the upstream")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "fairing.list_responses",
		Credentials: fairingTestCredentials,
		Input:       map[string]any{"starting_after": "a", "ending_before": "b"},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestFairingUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		wantCode   string
		wantStatus int
	}{
		{http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{http.StatusForbidden, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newFairingTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "fairing.list_responses",
				Credentials: fairingTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestFairingInvalidPayload(t *testing.T) {
	t.Parallel()

	executor := newFairingTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":"not an array"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "fairing.list_responses",
		Credentials: fairingTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestFairingCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newFairingTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "   ", "not json", `{"baseUrl":"https://example.test"}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "fairing.list_responses",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestFairingUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newFairingTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "fairing.other", Credentials: fairingTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
