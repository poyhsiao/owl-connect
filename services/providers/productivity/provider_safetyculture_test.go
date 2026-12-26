package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const safetycultureTestCredentials = `{"apiKey":"sc-secret"}`

func newSafetycultureTestExecutor(t *testing.T, handler http.HandlerFunc) *safetycultureExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSafetycultureExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestSafetycultureActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "safetyculture.search_inspections", input: map[string]any{"fields": []any{"audit_id"}, "limit": 2},
			wantMethod: http.MethodGet, wantPath: "/audits/search",
			response: `{"count":1,"total":1,"audits":[{"audit_id":"a1"}]}`,
			check: func(t *testing.T, out any) {
				result := out.(map[string]any)
				if result["count"] != 1 || len(result["inspections"].([]any)) != 1 {
					t.Fatalf("unexpected inspections: %v", result)
				}
			},
		},
		{
			action: "safetyculture.get_inspection", input: map[string]any{"inspectionId": "a1"},
			wantMethod: http.MethodGet, wantPath: "/inspections/v1/inspections/a1",
			response: `{"inspection":{"id":"a1"}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["inspection"].(map[string]any)["id"] != "a1" {
					t.Fatalf("unexpected inspection: %v", out)
				}
			},
		},
		{
			action: "safetyculture.create_action", input: map[string]any{"title": "Fix hazard"},
			wantMethod: http.MethodPost, wantPath: "/tasks/v1/actions",
			response: `{"action_id":"act1"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["actionId"] != "act1" {
					t.Fatalf("unexpected actionId: %v", out)
				}
			},
		},
		{
			action: "safetyculture.get_action", input: map[string]any{"actionId": "act1"},
			wantMethod: http.MethodGet, wantPath: "/tasks/v1/actions/act1",
			response: `{"action":{"action_id":"act1"},"read_only":false}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["action"].(map[string]any)["action_id"] != "act1" {
					t.Fatalf("unexpected action: %v", out)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSafetycultureTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath || r.Header.Get("Authorization") != "Bearer sc-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
				}
				if tc.action == "safetyculture.create_action" {
					body := map[string]any{}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if body["title"] != "Fix hazard" {
						t.Errorf("unexpected body: %#v", body)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: safetycultureTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out)
		})
	}
}

func TestSafetycultureValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSafetycultureTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"sc-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "safetyculture.search_inspections", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "safetyculture.create_action", Credentials: safetycultureTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "safetyculture.search_inspections", Credentials: safetycultureTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sc-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "safetyculture.unknown", Credentials: safetycultureTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
