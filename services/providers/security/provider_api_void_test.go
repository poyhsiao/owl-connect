package security

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const apiVoidTestCredentials = `{"apiKey":"test-key"}`

func newApiVoidTestExecutor(t *testing.T, handler http.HandlerFunc) *apiVoidExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewApiVoidExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestApiVoidActions(t *testing.T) {
	t.Parallel()

	type request struct {
		path string
		body map[string]any
	}
	var requests []request
	executor := newApiVoidTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.Header.Get("X-API-Key") != "test-key" || r.Header.Get("content-type") != "application/json" {
			t.Errorf("headers = %v", r.Header)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		requests = append(requests, request{path: r.URL.Path, body: body})
		w.Header().Set("X-Service-Quota", "call-usage=1;available=99;reset=1700000000;overage-allowed=true;overage-enabled=false;overage-value=2;overage-limit=10")
		_, _ = io.WriteString(w, `{"credits":{"remained":99}}`)
	})

	for name, testCase := range map[string]struct {
		action string
		input  map[string]any
		path   string
		body   map[string]any
	}{
		"account": {
			action: "api_void.get_account_info",
			path:   "/v2/account-info",
			body:   map[string]any{},
		},
		"ip": {
			action: "api_void.check_ip_reputation",
			input: map[string]any{
				"ip":                "8.8.8.8",
				"excludeEngines":    "engine-a",
				"spamhausKey":       "spam-key",
				"disableReverseDns": true,
			},
			path: "/v2/ip-reputation",
			body: map[string]any{
				"ip":                  "8.8.8.8",
				"exclude_engines":     "engine-a",
				"spamhaus_key":        "spam-key",
				"disable_reverse_dns": true,
			},
		},
		"domain": {
			action: "api_void.check_domain_reputation",
			input: map[string]any{
				"host":               "example.com",
				"includeDomainAge":   true,
				"domainAgeCacheOnly": true,
			},
			path: "/v2/domain-reputation",
			body: map[string]any{
				"host":                  "example.com",
				"include_domain_age":    true,
				"domain_age_cache_only": true,
			},
		},
		"url": {
			action: "api_void.check_url_reputation",
			input:  map[string]any{"url": "https://93.184.216.34/article"},
			path:   "/v2/url-reputation",
			body:   map[string]any{"url": "https://93.184.216.34/article"},
		},
		"email": {
			action: "api_void.verify_email",
			input:  map[string]any{"email": "user@example.com"},
			path:   "/v2/email-verify",
			body:   map[string]any{"email": "user@example.com"},
		},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    testCase.action,
			Credentials: apiVoidTestCredentials,
			Input:       testCase.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		result := out.(map[string]any)
		if data := result["data"].(map[string]any); data["credits"] == nil {
			t.Fatalf("%s data = %#v", name, data)
		}
		quota := result["quota"].(map[string]any)
		if quota["callUsage"] != 1 || quota["available"] != 99 || quota["reset"] != 1700000000 ||
			quota["overageAllowed"] != true || quota["overageEnabled"] != false ||
			quota["overageValue"] != 2 || quota["overageLimit"] != 10 {
			t.Fatalf("%s quota = %#v", name, quota)
		}
		last := requests[len(requests)-1]
		if last.path != testCase.path {
			t.Fatalf("%s path = %s, want %s", name, last.path, testCase.path)
		}
		for key, want := range testCase.body {
			if last.body[key] != want {
				t.Fatalf("%s body[%s] = %#v, want %#v", name, key, last.body[key], want)
			}
		}
	}
}

func TestApiVoidMissingQuotaHeader(t *testing.T) {
	t.Parallel()

	executor := newApiVoidTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"credits":{"remained":1}}`)
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_void.get_account_info",
		Credentials: apiVoidTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_account_info: %v", err)
	}
	if quota := out.(map[string]any)["quota"]; quota != nil {
		t.Fatalf("quota = %#v, want nil", quota)
	}
}

func TestApiVoidInputErrors(t *testing.T) {
	t.Parallel()

	executor := newApiVoidTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the upstream must not be called")
	})
	for name, testCase := range map[string]struct {
		action string
		input  map[string]any
	}{
		"invalid ip":       {action: "api_void.check_ip_reputation", input: map[string]any{"ip": "not-an-ip"}},
		"missing ip":       {action: "api_void.check_ip_reputation"},
		"missing host":     {action: "api_void.check_domain_reputation"},
		"missing url":      {action: "api_void.check_url_reputation"},
		"relative url":     {action: "api_void.check_url_reputation", input: map[string]any{"url": "/relative"}},
		"private url":      {action: "api_void.check_url_reputation", input: map[string]any{"url": "http://127.0.0.1/admin"}},
		"email and domain": {action: "api_void.verify_email", input: map[string]any{"email": "a@b.com", "domain": "b.com"}},
		"neither":          {action: "api_void.verify_email"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    testCase.action,
			Credentials: apiVoidTestCredentials,
			Input:       testCase.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}

func TestApiVoidUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := ""
	executor := newApiVoidTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	run := func() error {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "api_void.get_account_info",
			Credentials: apiVoidTestCredentials,
		})
		return err
	}

	status, body = http.StatusTooManyRequests, `{"error":"slow down"}`
	providertest.AssertRuntimeCode(t, run(), "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":"bad key"}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusBadRequest, `{"error":"bad request"}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusInternalServerError, `{"error":"boom"}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusOK, `not json`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusOK, `[]`
	providertest.AssertRuntimeCode(t, run(), "provider_error")
}

func TestApiVoidCredentialAndActionErrors(t *testing.T) {
	t.Parallel()

	executor := newApiVoidTestExecutor(t, func(http.ResponseWriter, *http.Request) {})
	for name, credentials := range map[string]string{
		"missing":   "",
		"bad json":  "not-json",
		"blank key": `{"apiKey":"  "}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "api_void.get_account_info",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_void.unknown",
		Credentials: apiVoidTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
