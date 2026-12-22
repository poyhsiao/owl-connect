package comms

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const callerapiTestCredentials = `{"apiKey":"test-key"}`

func newCallerapiTestExecutor(t *testing.T, handler http.HandlerFunc) *callerapiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCallerapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

// A numeric id above 2^53 keeps every digit: identity queries decode numbers
// exactly instead of rounding them through float64.
func TestCallerapiQueryIdentityKeepsExactNumericID(t *testing.T) {
	t.Parallel()

	executor := newCallerapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"success","id":9007199254740993}`)
	})

	identity, err := executor.QueryIdentity(context.Background(), callerapiTestCredentials)
	if err != nil || identity != "9007199254740993" {
		t.Fatalf("identity = %q, err = %v", identity, err)
	}
}

func TestCallerapiGetUserInformation(t *testing.T) {
	t.Parallel()

	var gotKey string
	executor := newCallerapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-auth")
		if r.URL.Path != "/api/me" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"status":"success","email":"a@example.com","credits_left":5}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callerapi.get_user_information", Credentials: callerapiTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_user_information: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("x-auth = %q", gotKey)
	}
	payload := out.(map[string]any)
	if payload["email"] != "a@example.com" || payload["credits_left"] != float64(5) {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestCallerapiGetPhoneNumberInformation(t *testing.T) {
	t.Parallel()

	var gotPath string
	var gotQuery url.Values
	executor := newCallerapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.EscapedPath(), r.URL.Query()
		_, _ = io.WriteString(w, `{"status":"success","data":{"phone":"+1 202 555 0100","is_spam":true}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "callerapi.get_phone_number_information",
		Input:       map[string]any{"phone": "+1 202 555 0100", "hlr": true},
		Credentials: callerapiTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_phone_number_information: %v", err)
	}
	if gotPath != "/api/lookup/%2B1%20202%20555%200100" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotQuery.Get("hlr") != "true" {
		t.Fatalf("hlr = %q", gotQuery.Get("hlr"))
	}
	data := out.(map[string]any)["data"].(map[string]any)
	if data["is_spam"] != true {
		t.Fatalf("data = %#v", data)
	}
}

func TestCallerapiHLRDefaultsFalse(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newCallerapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"status":"success"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "callerapi.get_phone_number_information", Input: map[string]any{"phone": "1"}, Credentials: callerapiTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_phone_number_information: %v", err)
	}
	if gotQuery.Get("hlr") != "false" {
		t.Fatalf("hlr = %q", gotQuery.Get("hlr"))
	}
}

func TestCallerapiUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", 429},
		{"payment required", http.StatusPaymentRequired, `{"message":"credits"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"detail":"bad phone"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
		{"payload unauthorized", http.StatusOK, `{"status":"unauthorized","message":"nope"}`, "provider_error", 502},
		{"payload error", http.StatusOK, `{"status":"error"}`, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newCallerapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "callerapi.get_user_information", Credentials: callerapiTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestCallerapiMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, body := range []string{``, `[]`, `"text"`} {
		executor := newCallerapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "callerapi.get_user_information", Credentials: callerapiTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	}
}

func TestCallerapiCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCallerapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "callerapi.get_user_information", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCallerapiUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewCallerapiExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "callerapi.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
