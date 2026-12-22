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

const enchargeTestCredentials = `{"apiKey":"test-key"}`

func newEnchargeTestExecutor(t *testing.T, handler http.HandlerFunc) *enchargeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEnchargeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEnchargeSendEmail(t *testing.T) {
	t.Parallel()

	var gotToken string
	var gotBody map[string]any
	executor := newEnchargeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("X-Encharge-Token")
		if r.Method != http.MethodPost || r.URL.Path != "/emails/send" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"id":"email-1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "encharge.send_email",
		Input: map[string]any{
			"contentType":        "html",
			"content":            "<p>Hello</p>",
			"to":                 map[string]any{"userId": "user-1"},
			"from":               "sender@example.com",
			"subject":            "Hi",
			"templateProperties": map[string]any{"name": "Ada"},
			"unsubscribeCheck":   false,
			"cc":                 "cc@example.com",
		},
		Credentials: enchargeTestCredentials,
	})
	if err != nil {
		t.Fatalf("send_email: %v", err)
	}
	if gotToken != "test-key" {
		t.Fatalf("X-Encharge-Token = %q", gotToken)
	}
	if gotBody["html"] != "<p>Hello</p>" || gotBody["subject"] != "Hi" || gotBody["cc"] != "cc@example.com" {
		t.Fatalf("body = %#v", gotBody)
	}
	if gotBody["unsubscribeCheck"] != false {
		t.Fatalf("unsubscribeCheck = %#v", gotBody["unsubscribeCheck"])
	}
	if _, ok := gotBody["bcc"]; ok {
		t.Fatalf("bcc should be omitted: %#v", gotBody)
	}
	payload := out.(map[string]any)
	if payload["ok"] != true {
		t.Fatalf("payload = %#v", payload)
	}
	if response, ok := payload["response"].(map[string]any); !ok || response["id"] != "email-1" {
		t.Fatalf("response = %#v", payload["response"])
	}
}

func TestEnchargeSendEmailEmptyResponse(t *testing.T) {
	t.Parallel()

	executor := newEnchargeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "encharge.send_email",
		Input:       map[string]any{"contentType": "template", "content": "welcome", "to": "a@example.com", "from": "b@example.com"},
		Credentials: enchargeTestCredentials,
	})
	if err != nil {
		t.Fatalf("send_email: %v", err)
	}
	if payload := out.(map[string]any); payload["ok"] != true || payload["response"] != nil {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestEnchargeInputValidation(t *testing.T) {
	t.Parallel()

	executor := newEnchargeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing content type", map[string]any{"content": "x"}},
		{"missing content", map[string]any{"contentType": "text"}},
		{"missing subject", map[string]any{"contentType": "text", "content": "x"}},
		{"blank subject", map[string]any{"contentType": "html", "content": "x", "subject": "  "}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "encharge.send_email",
				Input:       test.input,
				Credentials: enchargeTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestEnchargeUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"error":"missing to"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
		{"invalid json error body", http.StatusBadGateway, `oops`, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newEnchargeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "encharge.send_email",
				Input:       map[string]any{"contentType": "text", "content": "x", "subject": "s"},
				Credentials: enchargeTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestEnchargeMalformedSuccessResponse(t *testing.T) {
	t.Parallel()

	for _, body := range []string{`"ok"`, `[1]`, `null extra`} {
		executor := newEnchargeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "encharge.send_email",
			Input:       map[string]any{"contentType": "text", "content": "x", "subject": "s"},
			Credentials: enchargeTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	}
}

func TestEnchargeCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newEnchargeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "encharge.send_email",
			Input:       map[string]any{"contentType": "text", "content": "x", "subject": "s"},
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestEnchargeUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewEnchargeExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "encharge.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
