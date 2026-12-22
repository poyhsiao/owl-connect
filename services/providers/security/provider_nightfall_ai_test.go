package security

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const nightfallAITestCredentials = `{"apiKey":"nf-secret"}`

func newNightfallAITestExecutor(t *testing.T, handler http.HandlerFunc) *NightfallAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &NightfallAIExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestNightfallAIScanText(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newNightfallAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v3/scan" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer nf-secret" {
			t.Fatalf("Authorization = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"findings":[[{"finding":"4111 1111 1111 1111"}]],"redactedPayload":["[REDACTED]"],"requestId":"r1"}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nightfall_ai.scan_text",
		Credentials: nightfallAITestCredentials,
		Input: map[string]any{
			"payload":     []any{"my card is 4111 1111 1111 1111"},
			"policyUUIDs": []any{"policy-1"},
			"policy":      map[string]any{"contextBytes": float64(4)},
		},
	})
	if err != nil {
		t.Fatalf("scan_text: %v", err)
	}

	if payload, ok := body["payload"].([]any); !ok || len(payload) != 1 {
		t.Fatalf("payload = %#v", body["payload"])
	}
	if policies, ok := body["policyUUIDs"].([]any); !ok || policies[0] != "policy-1" {
		t.Fatalf("policyUUIDs = %#v", body["policyUUIDs"])
	}
	if policy, ok := body["policy"].(map[string]any); !ok || policy["contextBytes"] != float64(4) {
		t.Fatalf("policy = %#v", body["policy"])
	}

	record := out.(map[string]any)
	if record["requestId"] != "r1" {
		t.Fatalf("output = %#v", record)
	}
}

func TestNightfallAICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newNightfallAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "nightfall_ai.scan_text",
			Credentials: credentials,
			Input:       map[string]any{"payload": []any{"x"}},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestNightfallAIUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{status: http.StatusUnauthorized, body: `{"message":"bad key nf-secret"}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusForbidden, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
		{status: http.StatusBadRequest, body: `{"code":400,"message":"invalid","description":"payload"}`, code: "provider_error", want: http.StatusBadRequest},
		{status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			executor := newNightfallAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "nightfall_ai.scan_text",
				Credentials: nightfallAITestCredentials,
				Input:       map[string]any{"payload": []any{"x"}},
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if tc.status == http.StatusUnauthorized {
				if got := err.Error(); got != "bad key [REDACTED]" {
					t.Fatalf("message = %q", got)
				}
			}
		})
	}
}

func TestNightfallAIInvalidResponses(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"invalid json": `not json`,
		"array":        `[]`,
		"empty":        ``,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			executor := newNightfallAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "nightfall_ai.scan_text",
				Credentials: nightfallAITestCredentials,
				Input:       map[string]any{"payload": []any{"x"}},
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestNightfallAIUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newNightfallAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "nightfall_ai.other"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
