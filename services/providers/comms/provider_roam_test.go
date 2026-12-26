package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const roamTestCredentials = `{"apiKey":"roam-secret"}`

func newRoamTestExecutor(t *testing.T, handler http.HandlerFunc) *roamExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRoamExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRoamActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantAuth string
		check    func(t *testing.T, body map[string]any, query map[string][]string)
		response string
	}{
		{
			action: "roam.send_message", input: map[string]any{"groupId": "grp-1", "text": "hello", "markdown": true},
			wantPath: "/chat.sendMessage", wantAuth: "Bearer roam-secret",
			check: func(t *testing.T, body map[string]any, _ map[string][]string) {
				recipients, ok := body["recipients"].([]any)
				if !ok || len(recipients) != 1 || recipients[0] != "grp-1" || body["text"] != "hello" || body["markdown"] != true {
					t.Fatalf("unexpected body: %#v", body)
				}
			},
			response: `{"chatId":"c1","status":"sent"}`,
		},
		{
			action: "roam.list_magicasts", input: map[string]any{"limit": 5},
			wantPath: "/magicast.list", wantAuth: "Bearer roam-secret",
			check: func(t *testing.T, _ map[string]any, query map[string][]string) {
				if len(query["limit"]) != 1 || query["limit"][0] != "5" {
					t.Fatalf("unexpected query: %v", query)
				}
			},
			response: `{"magicasts":[{"id":"m1"}],"nextCursor":"next"}`,
		},
		{
			action: "roam.get_magicast", input: map[string]any{"id": "m1"},
			wantPath: "/magicast.info", wantAuth: "Bearer roam-secret",
			check: func(t *testing.T, _ map[string]any, query map[string][]string) {
				if len(query["id"]) != 1 || query["id"][0] != "m1" {
					t.Fatalf("unexpected query: %v", query)
				}
			},
			response: `{"id":"m1","title":"Hello"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRoamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath || r.Header.Get("Authorization") != tc.wantAuth {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
				}
				body := map[string]any{}
				if r.Method == http.MethodPost {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				tc.check(t, body, r.URL.Query())
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: roamTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			switch tc.action {
			case "roam.send_message":
				if result["chatId"] != "c1" || result["status"] != "sent" {
					t.Fatalf("unexpected result: %v", result)
				}
			case "roam.list_magicasts":
				if result["nextCursor"] != "next" || len(result["magicasts"].([]map[string]any)) != 1 {
					t.Fatalf("unexpected result: %v", result)
				}
			default:
				if result["magicast"].(map[string]any)["title"] != "Hello" {
					t.Fatalf("unexpected result: %v", result)
				}
			}
		})
	}
}

func TestRoamValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRoamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"roam-secret invalid"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "roam.list_groups", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roam.send_message", Credentials: roamTestCredentials, Input: map[string]any{"groupId": "g"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roam.list_groups", Credentials: roamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "roam-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roam.unknown", Credentials: roamTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newRoamTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roam.list_groups", Credentials: roamTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
