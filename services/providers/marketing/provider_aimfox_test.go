package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const aimfoxTestCredentials = `{"apiKey":"secret"}`

func newAimfoxTestExecutor(t *testing.T, handler http.HandlerFunc) *AimfoxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &AimfoxExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestAimfoxListCampaigns(t *testing.T) {
	t.Parallel()

	executor := newAimfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/campaigns" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q", got)
		}
		query := r.URL.Query()
		if query.Get("outreach_type") != "outbound" || query.Get("accepts_profiles") != "true" {
			t.Fatalf("query = %#v", query)
		}
		_, _ = w.Write([]byte(`{"status":"ok","campaigns":[{"id":"campaign-1"}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aimfox.list_campaigns",
		Credentials: aimfoxTestCredentials,
		Input:       map[string]any{"outreach_type": "outbound", "accepts_profiles": true},
	})
	if err != nil {
		t.Fatalf("list_campaigns: %v", err)
	}
	record := out.(map[string]any)
	if record["status"] != "ok" || len(record["campaigns"].([]any)) != 1 {
		t.Fatalf("output = %#v", record)
	}
}

func TestAimfoxSearchLeads(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newAimfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/leads:search" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if r.URL.Query().Get("start") != "10" || r.URL.Query().Get("count") != "5" {
			t.Fatalf("query = %#v", r.URL.Query())
		}
		_, _ = w.Write([]byte(`{"status":"ok","leads":[{"id":"lead-1"}]}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aimfox.search_leads",
		Credentials: aimfoxTestCredentials,
		Input:       map[string]any{"keywords": "engineer", "start": 10, "count": 5, "unused": true},
	})
	if err != nil {
		t.Fatalf("search_leads: %v", err)
	}
	if body["keywords"] != "engineer" {
		t.Fatalf("body = %#v", body)
	}
	if _, ok := body["unused"]; ok {
		t.Fatalf("unrelated input forwarded = %#v", body)
	}
	if out.(map[string]any)["status"] != "ok" {
		t.Fatalf("output = %#v", out)
	}
}

func TestAimfoxInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAimfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{name: "missing campaign", actionID: "aimfox.get_campaign"},
		{name: "missing profile", actionID: "aimfox.add_profile_to_campaign", input: map[string]any{"campaign_id": "c"}},
		{name: "missing bucket", actionID: "aimfox.list_interactions", input: map[string]any{"from": 1, "to": 2}},
		{name: "missing from", actionID: "aimfox.list_interactions", input: map[string]any{"bucket": "1 day", "to": 2}},
		{name: "inverted range", actionID: "aimfox.list_interactions", input: map[string]any{"bucket": "1 day", "from": 5, "to": 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: aimfoxTestCredentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAimfoxCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAimfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "aimfox.list_campaigns",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAimfoxUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusNotFound, code: "provider_error", want: http.StatusNotFound},
		{status: http.StatusInternalServerError, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newAimfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":{"message":"failed"}}`))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "aimfox.list_campaigns",
				Credentials: aimfoxTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAimfoxInvalidResponses(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"non-object":        `[]`,
		"missing campaigns": `{"status":"ok"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			executor := newAimfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "aimfox.list_campaigns",
				Credentials: aimfoxTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}
