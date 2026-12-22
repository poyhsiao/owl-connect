package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tpscheckTestCredentials = `{"apiKey":"secret"}`

func newTpscheckTestExecutor(t *testing.T, handler http.HandlerFunc) *TpscheckExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &TpscheckExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestTpscheckActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name:    "credits",
			action:  "tpscheck.get_credits",
			method:  http.MethodGet,
			path:    "/credits",
			payload: `{"requests_used":1,"requests_remaining":9,"monthly_limit":10,"plan":"free","reset_date":"2026-01-01"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["requests_remaining"] != float64(9) {
					t.Errorf("output = %#v", out)
				}
			},
		},
		{
			name:    "check phone",
			action:  "tpscheck.check_phone",
			input:   map[string]any{"phone": " 01234567890 "},
			method:  http.MethodPost,
			path:    "/check",
			query:   "version=2",
			payload: `{"input":"01234567890","valid":true,"tps":false}`,
			check: func(t *testing.T, out map[string]any) {
				if out["valid"] != true || out["tps"] != false {
					t.Errorf("output = %#v", out)
				}
			},
		},
		{
			name:    "batch phones",
			action:  "tpscheck.batch_check_phones",
			input:   map[string]any{"phones": []any{" 01234567890 ", "09876543210"}},
			method:  http.MethodPost,
			path:    "/batch",
			query:   "version=2",
			payload: `{"total":"bad","results":[{"input":"01234567890"},{"input":"09876543210"}]}`,
			check: func(t *testing.T, out map[string]any) {
				if out["total"] != 2 {
					t.Errorf("total = %#v", out["total"])
				}
				if results := out["results"].([]any); len(results) != 2 {
					t.Errorf("results = %#v", results)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var request map[string]any
			executor := newTpscheckTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path || r.URL.RawQuery != test.query {
					t.Errorf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
				}
				if got := r.Header.Get("Authorization"); got != "Token secret" {
					t.Errorf("Authorization = %q", got)
				}
				if r.Body != nil {
					raw, _ := io.ReadAll(r.Body)
					_ = json.Unmarshal(raw, &request)
				}
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: tpscheckTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if test.name == "check phone" && request["phone"] != "01234567890" {
				t.Errorf("request = %#v", request)
			}
			if test.name == "batch phones" {
				phones := request["phones"].([]any)
				if len(phones) != 2 || phones[0] != "01234567890" {
					t.Errorf("phones = %#v", phones)
				}
			}
			test.check(t, out.(map[string]any))
		})
	}
}

func TestTpscheckErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusTooManyRequests, `{"detail":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"error":"bad phone"}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `[]`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `{"results":"nope"}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newTpscheckTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			action := "tpscheck.get_credits"
			input := map[string]any(nil)
			if test.payload == `{"results":"nope"}` {
				action = "tpscheck.batch_check_phones"
				input = map[string]any{"phones": []any{"01234567890"}}
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    action,
				Credentials: tpscheckTestCredentials,
				Input:       input,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestTpscheckInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newTpscheckTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"tpscheck.check_phone", map[string]any{}},
		{"tpscheck.batch_check_phones", map[string]any{}},
		{"tpscheck.batch_check_phones", map[string]any{"phones": []any{" "}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: tpscheckTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "tpscheck.get_credits",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestTpscheckUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newTpscheckTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tpscheck.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
