package geo

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const addressfinderTestCredentials = `{"apiKey":"test-key","apiSecret":"test-secret"}`

func addressfinderTestExecutor(t *testing.T, handler http.HandlerFunc) *addressfinderExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAddressfinderExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func addressfinderExecute(executor *addressfinderExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAddressfinderActions(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	var lastAuth string
	executor := addressfinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastQuery, lastAuth = r.URL.Query(), r.Header.Get("authorization")
		switch r.URL.Path {
		case "/au/address/autocomplete":
			_, _ = io.WriteString(w, `{"success":true,"completions":[{"full_address":"1 Main St","id":"au-1"}]}`)
		case "/au/address/metadata":
			_, _ = io.WriteString(w, `{"success":true,"id":"au-1","full_address":"1 Main St"}`)
		case "/au/address/v2/verification":
			_, _ = io.WriteString(w, `{"success":true,"matched":true,"address":{"full_address":"1 Main St"}}`)
		case "/nz/address/autocomplete":
			_, _ = io.WriteString(w, `{"success":true,"completions":[{"a":"2 Queen St","pxid":"nz-1","v":1}]}`)
		case "/nz/address/metadata":
			_, _ = io.WriteString(w, `{"success":true,"pxid":"nz-1"}`)
		case "/nz/address/verification":
			_, _ = io.WriteString(w, `{"success":true,"address":null}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := addressfinderExecute(executor, "addressfinder.find_au_addresses", map[string]any{
		"query":      "1 Main",
		"max":        float64(10),
		"stateCodes": []any{"NSW", "VIC"},
		"postBox":    "1",
	}, addressfinderTestCredentials)
	if err != nil {
		t.Fatalf("find_au_addresses: %v", err)
	}
	if lastQuery.Get("key") != "test-key" || lastQuery.Get("format") != "json" || lastQuery.Get("q") != "1 Main" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastQuery.Get("max") != "10" || lastQuery.Get("state_codes") != "NSW,VIC" || lastQuery.Get("post_box") != "1" {
		t.Fatalf("query = %v", lastQuery)
	}
	if lastAuth != "test-secret" {
		t.Fatalf("authorization = %q", lastAuth)
	}
	result := out.(map[string]any)
	if result["success"] != true {
		t.Fatalf("out = %#v", out)
	}
	if completions := result["completions"].([]any); len(completions) != 1 {
		t.Fatalf("completions = %#v", completions)
	}
	if meta := result["meta"].(map[string]any); meta["country"] != "au" || meta["endpoint"] != "/au/address/autocomplete" {
		t.Fatalf("meta = %#v", meta)
	}
	if _, ok := result["raw"].(map[string]any); !ok {
		t.Fatalf("raw = %#v", result["raw"])
	}

	out, err = addressfinderExecute(executor, "addressfinder.get_au_address_metadata", map[string]any{
		"id":     "au-1",
		"census": float64(2021),
	}, addressfinderTestCredentials)
	if err != nil {
		t.Fatalf("get_au_address_metadata: %v", err)
	}
	if lastQuery.Get("id") != "au-1" || lastQuery.Get("census") != "2021" {
		t.Fatalf("query = %v", lastQuery)
	}
	if address := out.(map[string]any)["address"].(map[string]any); address["full_address"] != "1 Main St" {
		t.Fatalf("address = %#v", address)
	}

	out, err = addressfinderExecute(executor, "addressfinder.verify_au_address", map[string]any{
		"query": "1 Main St",
	}, addressfinderTestCredentials)
	if err != nil {
		t.Fatalf("verify_au_address: %v", err)
	}
	verification := out.(map[string]any)
	if verification["matched"] != true {
		t.Fatalf("verification = %#v", verification)
	}

	if _, err := addressfinderExecute(executor, "addressfinder.find_nz_addresses", map[string]any{
		"query":      "2 Queen",
		"regionCode": "A",
	}, addressfinderTestCredentials); err != nil {
		t.Fatalf("find_nz_addresses: %v", err)
	}
	if lastQuery.Get("q") != "2 Queen" || lastQuery.Get("region_code") != "A" {
		t.Fatalf("query = %v", lastQuery)
	}

	if _, err := addressfinderExecute(executor, "addressfinder.get_nz_address_metadata", map[string]any{
		"pxid": "nz-1",
	}, addressfinderTestCredentials); err != nil {
		t.Fatalf("get_nz_address_metadata: %v", err)
	}

	out, err = addressfinderExecute(executor, "addressfinder.verify_nz_address", map[string]any{
		"query": "2 Queen St",
	}, addressfinderTestCredentials)
	if err != nil {
		t.Fatalf("verify_nz_address: %v", err)
	}
	if matched := out.(map[string]any)["matched"]; matched != nil {
		t.Fatalf("matched = %#v", matched)
	}
}

func TestAddressfinderInputErrors(t *testing.T) {
	t.Parallel()
	executor := addressfinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{"max": "ten"}, {"census": "2021"}} {
		action := "addressfinder.find_au_addresses"
		if _, ok := input["census"]; ok {
			action = "addressfinder.verify_au_address"
		}
		_, err := addressfinderExecute(executor, action, input, addressfinderTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := addressfinderExecute(executor, "addressfinder.unknown", map[string]any{}, addressfinderTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAddressfinderUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusBadRequest, `{"message":"bad query"}`, "provider_error"},
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{http.StatusOK, `{"success":false,"message":"invalid query"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		executor := addressfinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := addressfinderExecute(executor, "addressfinder.find_au_addresses", map[string]any{"query": "1 Main"}, addressfinderTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAddressfinderCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := addressfinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"key"}`, `{"apiKey":"key","apiSecret":"  "}`} {
		_, err := addressfinderExecute(executor, "addressfinder.find_au_addresses", map[string]any{"query": "1 Main"}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAddressfinderRedactsSecretsFromTransportError(t *testing.T) {
	t.Parallel()

	const apiKey, apiSecret = "addressfinder-test-key", "addressfinder-test-secret"
	executor := NewAddressfinderExecutor()
	executor.baseURL = "http://127.0.0.1:1"

	_, err := addressfinderExecute(executor, "addressfinder.find_au_addresses", map[string]any{"query": "1 Main"}, `{"apiKey":"`+apiKey+`","apiSecret":"`+apiSecret+`"}`)
	if err == nil {
		t.Fatal("expected a transport error")
	}
	for _, secret := range []string{apiKey, apiSecret} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("transport error leaked %q: %v", secret, err)
		}
	}
}
