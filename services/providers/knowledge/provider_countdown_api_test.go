package knowledge

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func countdownAPITestExecutor(t *testing.T, handler http.HandlerFunc) *countdownAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCountdownAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func countdownAPIExecute(executor *countdownAPIExecutor, action string, input map[string]any) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"secret"}`,
	})
}

func TestCountdownAPIExecutorGetAccountWrapsPayload(t *testing.T) {
	t.Parallel()
	executor := countdownAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("api key") != "secret" {
			t.Errorf("api key = %q", r.URL.Query().Get("api key"))
		}
		_, _ = io.WriteString(w, `{"request_info":{"success":true},"account_info":{"email":"a@b.co"}}`)
	})

	out, err := countdownAPIExecute(executor, "countdown_api.get_account", nil)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := out.(map[string]any)
	if result["successful"] != true {
		t.Fatalf("output = %#v", result)
	}
	data := result["data"].(map[string]any)
	if data["request_info"].(map[string]any)["success"] != true {
		t.Fatalf("data = %#v", data)
	}
}

func TestCountdownAPIExecutorSearchProductsSendsFilters(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := countdownAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"request_info":{"success":true},"results":[]}`)
	})

	_, err := countdownAPIExecute(executor, "countdown_api.search_products", map[string]any{
		"search_term":      "sandisk",
		"ebay_domain":      "ebay.com",
		"page":             float64(2),
		"num":              float64(120),
		"sold_items":       true,
		"customer_zipcode": "10001",
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	want := map[string]string{
		"api key":          "secret",
		"type":             "search",
		"search term":      "sandisk",
		"ebay domain":      "ebay.com",
		"page":             "2",
		"num":              "120",
		"sold items":       "true",
		"customer zipcode": "10001",
	}
	for name, value := range want {
		if got := lastQuery.Get(name); got != value {
			t.Fatalf("%s = %q, want %q", name, got, value)
		}
	}
}

func TestCountdownAPIExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := countdownAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"countdown_api.autocomplete", map[string]any{"ebay_domain": "ebay.com"}},
		{"countdown_api.search_products", map[string]any{}},
		{"countdown_api.search_products", map[string]any{"search_term": "x", "num": float64(10)}},
		{"countdown_api.get_product", map[string]any{}},
	}
	for _, test := range cases {
		_, err := countdownAPIExecute(executor, test.action, test.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := countdownAPIExecute(executor, "countdown_api.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCountdownAPIExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"request_info":{"message":"slow down"}}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{"bad key", http.StatusUnauthorized, `{"request_info":{"message":"bad key"}}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := countdownAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := countdownAPIExecute(executor, "countdown_api.get_account", nil)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestCountdownAPIExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := countdownAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "countdown_api.get_account",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
