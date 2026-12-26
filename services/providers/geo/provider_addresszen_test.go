package geo

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const addresszenTestCredentials = `{"apiKey":"test-key"}`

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

func TestAddresszenActions(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.Query()
		switch {
		case r.URL.Path == "/v1/keys/test-key":
			_, _ = io.WriteString(w, `{"code":0,"message":"ok","result":{"available":true,"context":"us","contexts":[]}}`)
		case r.URL.Path == "/v1/autocomplete/addresses":
			_, _ = io.WriteString(w, `{"code":0,"message":"ok","result":{"hits":[{"id":"h1","suggestion":"1 Main St"}]}}`)
		case r.URL.Path == "/v1/autocomplete/addresses/h1/usa":
			_, _ = io.WriteString(w, `{"code":0,"message":"ok","result":{"id":"h1","line_1":"1 Main St"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := addresszenExecute(executor, "addresszen.get_key_availability", map[string]any{}, addresszenTestCredentials)
	if err != nil {
		t.Fatalf("get_key_availability: %v", err)
	}
	if lastPath != "/v1/keys/test-key" {
		t.Fatalf("path = %q", lastPath)
	}
	if result := out.(map[string]any)["result"].(map[string]any); result["available"] != true {
		t.Fatalf("out = %#v", out)
	}

	out, err = addresszenExecute(executor, "addresszen.find_address", map[string]any{
		"query":   "1 Main",
		"context": "us",
		"country": "US",
		"limit":   float64(5),
	}, addresszenTestCredentials)
	if err != nil {
		t.Fatalf("find_address: %v", err)
	}
	if lastQuery.Get("api_key") != "test-key" || lastQuery.Get("query") != "1 Main" || lastQuery.Get("limit") != "5" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("context") != "us" || lastQuery.Get("country") != "US" {
		t.Fatalf("query = %v", lastQuery)
	}
	if hits := out.(map[string]any)["result"].(map[string]any)["hits"].([]any); len(hits) != 1 {
		t.Fatalf("hits = %#v", hits)
	}

	if _, err := addresszenExecute(executor, "addresszen.retrieve_address_usa", map[string]any{"address": "h1"}, addresszenTestCredentials); err != nil {
		t.Fatalf("retrieve_address_usa: %v", err)
	}
	if lastPath != "/v1/autocomplete/addresses/h1/usa" || lastQuery.Get("api_key") != "test-key" {
		t.Fatalf("request = %s?%v", lastPath, lastQuery)
	}
}

func TestAddresszenInputErrors(t *testing.T) {
	t.Parallel()
	executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"addresszen.retrieve_address_usa", map[string]any{}},
		{"addresszen.retrieve_address_usa", map[string]any{"address": "  "}},
		{"addresszen.find_address", map[string]any{"limit": "five"}},
		{"addresszen.find_address", map[string]any{}},
		{"addresszen.find_address", map[string]any{"query": "  "}},
		{"addresszen.find_address", map[string]any{"query": "1 Main", "limit": 0}},
		{"addresszen.find_address", map[string]any{"query": "1 Main", "limit": 101}},
		{"addresszen.find_address", map[string]any{"query": "1 Main", "limit": float64(1e30)}},
	} {
		_, err := addresszenExecute(executor, test.action, test.input, addresszenTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := addresszenExecute(executor, "addresszen.unknown", map[string]any{}, addresszenTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAddresszenUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusPaymentRequired, `{"message":"upgrade"}`, "rate_limited"},
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusServiceUnavailable, `{"message":"busy"}`, "rate_limited"},
		{http.StatusBadRequest, `{"message":"bad"}`, "provider_error"},
		{http.StatusNotFound, `{"message":"missing"}`, "provider_error"},
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{http.StatusOK, `[]`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := addresszenExecute(executor, "addresszen.find_address", map[string]any{"query": "1 Main"}, addresszenTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAddresszenCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := addresszenExecute(executor, "addresszen.get_key_availability", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAddresszenRedactsAPIKeyFromTransportError(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, apiKey string }{
		{"simple", "addresszen-test-key"},
		{"mixed characters", "az !'()*+/%:key"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := NewAddresszenExecutor()
			executor.baseURL = "http://127.0.0.1:1"

			_, err := addresszenExecute(executor, "addresszen.get_key_availability", map[string]any{}, `{"apiKey":"`+test.apiKey+`"}`)
			if err == nil {
				t.Fatal("expected a transport error")
			}
			for _, candidate := range []string{test.apiKey, url.PathEscape(test.apiKey), url.QueryEscape(test.apiKey), providers.JSEncode(test.apiKey)} {
				if strings.Contains(err.Error(), candidate) {
					t.Fatalf("transport error leaked the API key %q: %v", candidate, err)
				}
			}
		})
	}
}

func TestAddresszenNonJSONUpstreamErrorStatus(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		status int
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{http.StatusBadRequest, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, "plain text error body")
		})

		_, err := addresszenExecute(executor, "addresszen.find_address", map[string]any{"query": "1 Main"}, addresszenTestCredentials)
		providertest.RequireRuntimeStatus(t, err, test.code, test.want)
	}
}

func TestAddresszenRedactsAPIKeyFromUpstreamError(t *testing.T) {
	t.Parallel()

	const apiKey = "addresszen-secret-key"
	executor := addresszenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"Invalid api_key: `+apiKey+`"}`)
	})

	_, err := addresszenExecute(executor, "addresszen.find_address", map[string]any{"query": "1 Main"}, `{"apiKey":"`+apiKey+`"}`)
	if err == nil {
		t.Fatal("expected an upstream error")
	}
	if strings.Contains(err.Error(), apiKey) {
		t.Fatalf("error leaked credential: %v", err)
	}
}
