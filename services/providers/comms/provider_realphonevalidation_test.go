package comms

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"testing"
)

func realPhoneValidationTestExecutor(t *testing.T, handler http.HandlerFunc) *realPhoneValidationExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRealPhoneValidationExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestRealPhoneValidationExecutorStandardAndV3(t *testing.T) {
	t.Parallel()
	paths := make(map[string]bool)
	executor := realPhoneValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = true
		if r.URL.Query().Get("token") != "secret" || r.URL.Query().Get("output") != "json" {
			t.Errorf("query = %#v", r.URL.Query())
		}
		if r.URL.Path == "/rpvWebService/TurboV3.php" {
			_, _ = io.WriteString(w, `{"status":"connected","error_text":"","phone_type":"Mobile","caller_name":"Alice","carrier":"Acme","caller_type":"Consumer"}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"connected","error_text":"","phone_type":"Landline"}`)
	})

	standard, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "realphonevalidation.validate_phone_standard",
		Input:       map[string]any{"phone": "7275555555"},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("standard: %v", err)
	}
	if standard.(map[string]any)["phone_type"] != "Landline" {
		t.Fatalf("standard = %#v", standard)
	}
	v3, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "realphonevalidation.validate_phone_v3",
		Input:       map[string]any{"phone": "7275555555"},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("v3: %v", err)
	}
	if v3.(map[string]any)["caller_name"] != "Alice" || v3.(map[string]any)["carrier"] != "Acme" {
		t.Fatalf("v3 = %#v", v3)
	}
	if len(paths) != 2 {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestRealPhoneValidationExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := realPhoneValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"phone": "123"}, {"phone": "727-555-5555"}, {"phone": 7275555555}} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "realphonevalidation.validate_phone_standard",
			Input:       input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "realphonevalidation.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestRealPhoneValidationExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"throttled", http.StatusForbidden, `{}`, "rate_limited"},
		{"unauthorized", http.StatusOK, `{"status":"unauthorized","error_text":"token is not valid"}`, "provider_error"},
		{"invalid phone", http.StatusOK, `{"status":"invalid-phone","error_text":"bad phone number"}`, "provider_error"},
		{"server unavailable", http.StatusOK, `{"status":"server-unavailable","error_text":""}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{"error_text":"boom"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := realPhoneValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "realphonevalidation.validate_phone_standard",
				Input:       map[string]any{"phone": "7275555555"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestRealPhoneValidationExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := realPhoneValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "realphonevalidation.validate_phone_standard",
			Input:       map[string]any{"phone": "7275555555"},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
