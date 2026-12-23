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

func adyntelTestExecutor(t *testing.T, handler http.HandlerFunc) *adyntelExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAdyntelExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func adyntelExecute(executor *adyntelExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAdyntelExecutorSearchMetaAds(t *testing.T) {
	t.Parallel()
	executor := adyntelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/facebook" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body["api_key"] != "key-1" || body["email"] != "ada@example.com" || body["company_domain"] != "clay.com" {
			t.Errorf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"ads":[{"id":"ad-1"},{"id":2}],"continuation_token":"next","is_last_page":false,"number_of_ads":1}`)
	})

	out, err := adyntelExecute(executor, "adyntel.search_meta_ads", map[string]any{"company_domain": "clay.com"}, `{"apiKey":"key-1","email":"ada@example.com"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	ads, _ := result["ads"].([]any)
	if len(ads) != 2 || result["continuation_token"] != "next" || result["is_last_page"] != false || result["number_of_ads"] != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestAdyntelExecutorNoContent(t *testing.T) {
	t.Parallel()
	executor := adyntelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	out, err := adyntelExecute(executor, "adyntel.search_tiktok_ads", map[string]any{"keyword": "shoes"}, `{"apiKey":"key-1","email":"ada@example.com"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["no_results"] != true || result["raw"] != nil {
		t.Fatalf("result = %#v", result)
	}
	ads, _ := result["ads"].([]any)
	if len(ads) != 0 {
		t.Fatalf("ads = %#v", ads)
	}
}

func TestAdyntelExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := adyntelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		actionID string
		input    map[string]any
	}{
		{"adyntel.search_meta_ads", map[string]any{}},
		{"adyntel.search_google_ads", map[string]any{}},
		{"adyntel.search_linkedin_ads", map[string]any{}},
		{"adyntel.search_tiktok_ads", map[string]any{}},
		{"adyntel.get_tiktok_ad_details", map[string]any{}},
		{"adyntel.get_domain_keywords", map[string]any{}},
	}
	for _, test := range cases {
		_, err := adyntelExecute(executor, test.actionID, test.input, `{"apiKey":"key-1","email":"ada@example.com"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "adyntel.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAdyntelExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"payment required", http.StatusPaymentRequired, `{"detail":"out of credits"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad domain"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
		{"invalid json", http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := adyntelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := adyntelExecute(executor, "adyntel.search_tiktok_ads", map[string]any{"keyword": "shoes"}, `{"apiKey":"key-1","email":"ada@example.com"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAdyntelExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := adyntelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{
		"",
		"not-json",
		`{"apiKey":"key-1"}`,
		`{"apiKey":"key-1","email":"  "}`,
		`{"email":"ada@example.com"}`,
	} {
		_, err := adyntelExecute(executor, "adyntel.search_tiktok_ads", map[string]any{"keyword": "shoes"}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
