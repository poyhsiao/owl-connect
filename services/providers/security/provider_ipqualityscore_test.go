package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ipqualityscoreTestCredentials = `{"apiKey":"secret"}`

func newIPQualityScoreTestExecutor(t *testing.T, handler http.HandlerFunc) *IPQualityScoreExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &IPQualityScoreExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestIPQualityScoreCheckIPReputation(t *testing.T) {
	t.Parallel()

	executor := newIPQualityScoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/json/ip/secret/8.8.8.8" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		for name, want := range map[string]string{
			"strictness":                 "2",
			"allow_public_access_points": "true",
			"user_agent":                 "test-agent",
			"user_language":              "en",
		} {
			if got := r.URL.Query().Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}

		_, _ = io.WriteString(w, `{"success":true,"message":"ok","fraud_score":10,"request_id":"r1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ipqualityscore.check_ip_reputation",
		Credentials: ipqualityscoreTestCredentials,
		Input: map[string]any{
			"ipAddress":               "8.8.8.8",
			"strictness":              2,
			"allowPublicAccessPoints": true,
			"userAgent":               "test-agent",
			"userLanguage":            "en",
		},
	})
	if err != nil {
		t.Fatalf("check_ip_reputation: %v", err)
	}

	record := out.(map[string]any)
	if record["success"] != true || record["fraud_score"] != float64(10) || record["request_id"] != "r1" {
		t.Fatalf("record = %#v", record)
	}
}

func TestIPQualityScoreValidatePhone(t *testing.T) {
	t.Parallel()

	executor := newIPQualityScoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/api/json/phone/secret/+14155550100" {
			t.Errorf("path = %q", r.URL.EscapedPath())
		}
		if got := r.URL.Query()["country[]"]; len(got) != 2 || got[0] != "US" || got[1] != "CA" {
			t.Errorf("country[] = %v", got)
		}
		if got := r.URL.Query().Get("strictness"); got != "1" {
			t.Errorf("strictness = %q", got)
		}

		_, _ = io.WriteString(w, `{"success":true,"message":"ok","valid":true}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ipqualityscore.validate_phone",
		Credentials: ipqualityscoreTestCredentials,
		Input: map[string]any{
			"phone":      "+14155550100",
			"country":    []any{"us", "ca"},
			"strictness": 1,
		},
	})
	if err != nil {
		t.Fatalf("validate_phone: %v", err)
	}
	if out.(map[string]any)["valid"] != true {
		t.Fatalf("record = %#v", out)
	}
}

func TestIPQualityScoreScanURL(t *testing.T) {
	t.Parallel()

	executor := newIPQualityScoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.EscapedPath(), "/api/json/url/secret/https:%2F%2Fexample.test%2Fa"; got != want {
			t.Errorf("path = %q, want %q", got, want)
		}

		_, _ = io.WriteString(w, `{"success":true,"message":"ok"}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ipqualityscore.scan_url",
		Credentials: ipqualityscoreTestCredentials,
		Input:       map[string]any{"url": "https://example.test/a"},
	}); err != nil {
		t.Fatalf("scan_url: %v", err)
	}
}

func TestIPQualityScoreInputValidation(t *testing.T) {
	t.Parallel()

	executor := newIPQualityScoreTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{name: "missing ip", action: "ipqualityscore.check_ip_reputation", input: map[string]any{}},
		{name: "invalid ip", action: "ipqualityscore.check_ip_reputation", input: map[string]any{"ipAddress": "not-an-ip"}},
		{name: "missing email", action: "ipqualityscore.validate_email", input: map[string]any{}},
		{name: "missing phone", action: "ipqualityscore.validate_phone", input: map[string]any{}},
		{name: "missing url", action: "ipqualityscore.scan_url", input: map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: ipqualityscoreTestCredentials,
				Input:       test.input,
			})
			providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, contract.ErrInvalidInput.Status)
		})
	}
}

func TestIPQualityScoreRedactsAPIKeyFromTransportError(t *testing.T) {
	t.Parallel()

	const apiKey = "super-secret-key"
	executor := &IPQualityScoreExecutor{BaseURL: "http://127.0.0.1:1"}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ipqualityscore.check_ip_reputation",
		Credentials: `{"apiKey":"` + apiKey + `"}`,
		Input:       map[string]any{"ipAddress": "8.8.8.8"},
	})
	if err == nil {
		t.Fatal("expected a transport error")
	}
	if strings.Contains(err.Error(), apiKey) {
		t.Fatalf("transport error leaked the API key: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("transport error was not redacted: %v", err)
	}
}

func TestIPQualityScoreCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newIPQualityScoreTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "   ", "not json", `{"baseUrl":"https://example.test"}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "ipqualityscore.check_ip_reputation",
			Credentials: credentials,
			Input:       map[string]any{"ipAddress": "8.8.8.8"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestIPQualityScoreUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{name: "rate limited", status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{name: "insufficient credits", status: http.StatusPaymentRequired, body: `{"message":"insufficient credits"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"message":"invalid api key"}`, code: "provider_error", want: http.StatusBadGateway},
		{name: "bad request", status: http.StatusBadRequest, body: `{"message":"invalid ip address"}`, code: "provider_error", want: http.StatusBadRequest},
		{name: "server error", status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
		{name: "success false", status: http.StatusOK, body: `{"success":false,"message":"invalid api key"}`, code: "provider_error", want: http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newIPQualityScoreTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "ipqualityscore.check_ip_reputation",
				Credentials: ipqualityscoreTestCredentials,
				Input:       map[string]any{"ipAddress": "8.8.8.8"},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestIPQualityScoreMalformedResponse(t *testing.T) {
	t.Parallel()

	executor := newIPQualityScoreTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ipqualityscore.check_ip_reputation",
		Credentials: ipqualityscoreTestCredentials,
		Input:       map[string]any{"ipAddress": "8.8.8.8"},
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrProviderRequest.Code, contract.ErrProviderRequest.Status)
}

func TestIPQualityScoreUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newIPQualityScoreTestExecutor(t, func(http.ResponseWriter, *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ipqualityscore.nope"})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, contract.ErrActionNotFound.Status)
}
