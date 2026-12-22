package geo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func googleAddressValidationTestExecutor(t *testing.T, handler http.HandlerFunc) *googleAddressValidationExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGoogleAddressValidationExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func googleAddressValidationExecute(executor *googleAddressValidationExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestGoogleAddressValidationExecutorValidateAddress(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	var lastBody map[string]any
	executor := googleAddressValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1:validateAddress" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		_, _ = io.WriteString(w, `{"result":{"verdict":{"addressComplete":true}}}`)
	})

	input := map[string]any{"address": map[string]any{"regionCode": "US", "addressLines": []any{"1600 Amphitheatre Pkwy"}}}
	out, err := googleAddressValidationExecute(executor, "google_address_validation.validate_address", input, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("key") != "secret" {
		t.Fatalf("query = %v", lastQuery)
	}
	if _, ok := lastBody["address"].(map[string]any); !ok {
		t.Fatalf("body = %#v", lastBody)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if _, ok := result["result"].(map[string]any); !ok {
		t.Fatalf("result = %#v", result)
	}
}

func TestGoogleAddressValidationExecutorFeedback(t *testing.T) {
	t.Parallel()
	executor := googleAddressValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1:provideValidationFeedback" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{}`)
	})

	out, err := googleAddressValidationExecute(executor, "google_address_validation.provide_validation_feedback", map[string]any{"conclusion": "VALIDATED_VERSION_USED"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, ok := out.(map[string]any)
	if !ok || len(result) != 0 {
		t.Fatalf("output = %#v", out)
	}
}

func TestGoogleAddressValidationExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, "rate_limited"},
		{"bad request", http.StatusBadRequest, `{"error":{"message":"bad address"}}`, "invalid_input"},
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, "invalid_input"},
		{"forbidden", http.StatusForbidden, `{"error":{"message":"blocked"}}`, "invalid_input"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := googleAddressValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := googleAddressValidationExecute(executor, "google_address_validation.validate_address", map[string]any{"address": map[string]any{"regionCode": "US"}}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestGoogleAddressValidationExecutorInvalidResponse(t *testing.T) {
	t.Parallel()
	executor := googleAddressValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `not json`)
	})

	_, err := googleAddressValidationExecute(executor, "google_address_validation.validate_address", map[string]any{"address": map[string]any{"regionCode": "US"}}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestGoogleAddressValidationExecutorUnknownAction(t *testing.T) {
	t.Parallel()
	executor := googleAddressValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "google_address_validation.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestGoogleAddressValidationExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := googleAddressValidationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := googleAddressValidationExecute(executor, "google_address_validation.validate_address", map[string]any{"address": map[string]any{"regionCode": "US"}}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
