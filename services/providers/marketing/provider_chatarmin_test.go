package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const chatarminTestCredentials = `{"apiKey":"chatarmin-key"}`

func chatarminTestExecutor(t *testing.T, handler http.HandlerFunc) *chatarminExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChatarminExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func chatarminExecute(executor *chatarminExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestChatarminListContacts(t *testing.T) {
	t.Parallel()
	executor := chatarminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/contacts" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("search") != "ada" {
			t.Errorf("query = %v", r.URL.Query())
		}
		if r.Header.Get("Authorization") != "Bearer chatarmin-key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"c1"}],"pagination":{"page":2,"total":1}}`)
	})

	out, err := chatarminExecute(executor, "chatarmin.list_contacts", map[string]any{"page": float64(2), "search": "ada"}, chatarminTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := out.(map[string]any)
	if len(result["data"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
	if result["pagination"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("pagination = %#v", result["pagination"])
	}
}

func TestChatarminGetContactEscapesPath(t *testing.T) {
	t.Parallel()
	executor := chatarminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/contacts/a b" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":"a b","firstname":"Ada"}`)
	})

	out, err := chatarminExecute(executor, "chatarmin.get_contact", map[string]any{"contactId": "a b"}, chatarminTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	contact := out.(map[string]any)["contact"].(map[string]any)
	if contact["firstname"] != "Ada" {
		t.Fatalf("contact = %#v", contact)
	}
}

func TestChatarminSendMessage(t *testing.T) {
	t.Parallel()
	var body map[string]any
	executor := chatarminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/messages/send" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"id":"m1","status":"sent"}`)
	})

	out, err := chatarminExecute(executor, "chatarmin.send_message", map[string]any{
		"phone": "+15550001",
		"type":  "text",
		"text":  "hello",
	}, chatarminTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if body["text"] != "hello" || body["type"] != "text" {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["message"].(map[string]any)["id"] != "m1" {
		t.Fatalf("out = %#v", out)
	}
}

func TestChatarminFlowContactAnalytics(t *testing.T) {
	t.Parallel()
	var body map[string]any
	executor := chatarminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/flows/analyticsv2/f1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"data":{"c1":{"opens":2}}}`)
	})

	out, err := chatarminExecute(executor, "chatarmin.get_flow_contact_analytics", map[string]any{
		"flowId":     "f1",
		"contactIds": []any{"c1"},
	}, chatarminTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(body["contactIds"].([]any)) != 1 {
		t.Fatalf("body = %#v", body)
	}
	data := out.(map[string]any)["data"].(map[string]any)
	if _, ok := data["c1"]; !ok {
		t.Fatalf("data = %#v", data)
	}
}

func TestChatarminVoucherCodesAndWebhooks(t *testing.T) {
	t.Parallel()
	executor := chatarminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/voucher-pools/p1/vouchers":
			_, _ = io.WriteString(w, `{"added":[{"code":"AAA"}],"pool":"p1"}`)
		case "/webhooks":
			_, _ = io.WriteString(w, `[{"id":"w1","topic":"contact/created"}]`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := chatarminExecute(executor, "chatarmin.add_or_replace_voucher_codes", map[string]any{
		"poolId": "p1",
		"codes":  []any{"AAA"},
	}, chatarminTestCredentials)
	if err != nil {
		t.Fatalf("voucher codes: %v", err)
	}
	result := out.(map[string]any)
	if len(result["added"].([]any)) != 1 || result["raw"].(map[string]any)["pool"] != "p1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = chatarminExecute(executor, "chatarmin.list_webhooks", nil, chatarminTestCredentials)
	if err != nil {
		t.Fatalf("webhooks: %v", err)
	}
	if len(out.(map[string]any)["webhooks"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
}

func TestChatarminDeleteContact(t *testing.T) {
	t.Parallel()
	executor := chatarminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/contacts/c1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{}`)
	})

	out, err := chatarminExecute(executor, "chatarmin.delete_contact", map[string]any{"contactId": "c1"}, chatarminTestCredentials)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if out.(map[string]any)["success"] != true {
		t.Fatalf("out = %#v", out)
	}
}

func TestChatarminInvalidInput(t *testing.T) {
	t.Parallel()
	executor := chatarminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"chatarmin.get_contact", map[string]any{}},
		{"chatarmin.get_campaign", map[string]any{"campaignId": "  "}},
		{"chatarmin.get_flow", map[string]any{}},
		{"chatarmin.get_voucher_pool", map[string]any{}},
		{"chatarmin.remove_voucher_code", map[string]any{"poolId": "p1"}},
		{"chatarmin.delete_webhook", map[string]any{}},
		{"chatarmin.update_webhook", map[string]any{}},
	}
	for _, test := range cases {
		_, err := chatarminExecute(executor, test.action, test.input, chatarminTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := chatarminExecute(executor, "chatarmin.unknown", nil, chatarminTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestChatarminUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
		{"malformed json", http.StatusOK, `not json`, "provider_error"},
		{"invalid payload", http.StatusOK, `[]`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := chatarminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := chatarminExecute(executor, "chatarmin.list_flows", nil, chatarminTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestChatarminCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := chatarminTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := chatarminExecute(executor, "chatarmin.list_contacts", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
