package geo

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func addresszenTestExecutor(t *testing.T, handler http.HandlerFunc) *addresszenExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAddresszenExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func addresszenExecute(executor *addresszenExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAddresszenExecutorKeyAvailabilityUsesKeyPath(t *testing.T) {
	t.Parallel()
	var lastPath string
	executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		lastPath = r.URL.Path
		_, _ = io.WriteString(w, `{"code":200,"message":"ok","result":{"available":true,"context":"us","contexts":[]}}`)
	})

	out, err := addresszenExecute(executor, "addresszen.get_key_availability", map[string]any{}, `{"apiKey":"ak_secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/keys/ak_secret" {
		t.Fatalf("path = %q", lastPath)
	}
	result, _ := out.(map[string]any)
	if result["code"] != float64(200) {
		t.Fatalf("output = %#v", result)
	}
}

func TestAddresszenExecutorFindAddressSendsQuery(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/autocomplete/addresses" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"code":200,"message":"ok","result":{"hits":[]}}`)
	})

	_, err := addresszenExecute(executor, "addresszen.find_address", map[string]any{
		"query":   "1 Main",
		"context": "us",
		"country": "United States",
		"limit":   float64(5),
	}, `{"apiKey":"ak_secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	want := map[string]string{
		"api_key": "ak_secret",
		"query":   "1 Main",
		"context": "us",
		"country": "United States",
		"limit":   "5",
	}
	for name, value := range want {
		if got := lastQuery.Get(name); got != value {
			t.Fatalf("%s = %q, want %q", name, got, value)
		}
	}
}

func TestAddresszenExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"addresszen.find_address", map[string]any{}},
		{"addresszen.find_address", map[string]any{"query": "x", "limit": "5"}},
		{"addresszen.find_address", map[string]any{"query": "x", "limit": float64(101)}},
		{"addresszen.retrieve_address_usa", map[string]any{}},
	}
	for _, test := range cases {
		_, err := addresszenExecute(executor, test.action, test.input, `{"apiKey":"ak_secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := addresszenExecute(executor, "addresszen.unknown", nil, `{"apiKey":"ak_secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAddresszenExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := addresszenExecute(executor, "addresszen.get_key_availability", nil, `{"apiKey":"ak_secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
			var runtimeError *contract.RuntimeError
			if !errors.As(err, &runtimeError) || (test.code == "rate_limited" && runtimeError.Message != "slow down") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestAddresszenExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := addresszenExecute(executor, "addresszen.get_key_availability", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
