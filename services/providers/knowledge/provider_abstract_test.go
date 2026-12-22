package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const abstractValidationPayload = `{
  "email": "user@example.com",
  "autocorrect": "",
  "deliverability": "DELIVERABLE",
  "quality_score": 0.8,
  "is_valid_format": {"value": true, "text": "TRUE"},
  "is_free_email": {"value": false, "text": "FALSE"},
  "is_disposable_email": {"value": false, "text": "FALSE"},
  "is_role_email": {"value": false, "text": "FALSE"},
  "is_catchall_email": {"value": true, "text": "TRUE"},
  "is_mx_found": {"value": true, "text": "TRUE"},
  "is_smtp_valid": {"value": null, "text": "UNKNOWN"},
  "provider_field": "kept in raw"
}`

func abstractTestExecutor(t *testing.T, handler http.HandlerFunc) *abstractExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAbstractExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func abstractExecute(executor *abstractExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "abstract.validate_email",
		Input:       input,
		Credentials: credentials,
	})
}

func TestAbstractExecutorQueriesAndNormalizes(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := abstractTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		if r.URL.Path != "/v1/" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, abstractValidationPayload)
	})

	out, err := abstractExecute(executor, map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("api_key") != "secret" || lastQuery.Get("email") != "user@example.com" {
		t.Fatalf("query = %v", lastQuery)
	}

	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["email"] != "user@example.com" || result["deliverability"] != "DELIVERABLE" {
		t.Fatalf("identity fields = %#v", result)
	}
	if result["autocorrect"] != nil {
		t.Fatalf("autocorrect = %#v, want nil for blank", result["autocorrect"])
	}
	if result["qualityScore"] != 0.8 {
		t.Fatalf("qualityScore = %#v", result["qualityScore"])
	}
	validFormat, _ := result["isValidFormat"].(map[string]any)
	if validFormat["value"] != true || validFormat["text"] != "TRUE" {
		t.Fatalf("isValidFormat = %#v", validFormat)
	}
	smtp, _ := result["isSmtpValid"].(map[string]any)
	if smtp["value"] != nil || smtp["text"] != "UNKNOWN" {
		t.Fatalf("isSmtpValid = %#v", smtp)
	}
	raw, _ := result["raw"].(map[string]any)
	if raw["provider_field"] != "kept in raw" {
		t.Fatalf("raw = %#v", raw)
	}
}

func TestAbstractExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := abstractTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"email": ""},
		{"email": 42},
	} {
		_, err := abstractExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "abstract.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAbstractExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `plain text failure`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := abstractTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := abstractExecute(executor, map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)

			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && runtimeError.Message == "" {
				t.Fatalf("error %v has no upstream message", err)
			}
		})
	}
}

func TestAbstractExecutorSpecialStatuses(t *testing.T) {
	t.Parallel()
	executor := abstractTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"quota"}`)
	})

	_, err := abstractExecute(executor, map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Code != "rate_limited" || runtimeError.Status != http.StatusTooManyRequests {
		t.Fatalf("error = %v, want rate_limited/429", err)
	}
	if runtimeError.Message != "quota" {
		t.Fatalf("message = %q", runtimeError.Message)
	}
}

func TestAbstractExecutorOutputNormalizationErrors(t *testing.T) {
	t.Parallel()
	bodies := map[string]string{
		"non-json":            `not json`,
		"missing email":       `{"deliverability":"UNKNOWN"}`,
		"invalid check text":  `{"email":"a@b.co","deliverability":"UNKNOWN","quality_score":1,"is_valid_format":{"value":true,"text":"MAYBE"}}`,
		"invalid check value": `{"email":"a@b.co","deliverability":"UNKNOWN","quality_score":1,"is_valid_format":{"value":"yes","text":"TRUE"}}`,
		"missing quality":     `{"email":"a@b.co","deliverability":"UNKNOWN"}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := abstractTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			_, err := abstractExecute(executor, map[string]any{"email": "user@example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestAbstractExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := abstractTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := abstractExecute(executor, map[string]any{"email": "user@example.com"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
