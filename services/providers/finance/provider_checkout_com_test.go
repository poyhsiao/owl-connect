package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const checkoutComTestCredentials = `{"apiKey":"test-key","environment":"sandbox","prefix":"vkuhvk4v"}`

func checkoutComTestExecutor(t *testing.T, handler http.HandlerFunc) *checkoutComExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCheckoutComExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func checkoutComExecute(executor *checkoutComExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCheckoutComActions(t *testing.T) {
	t.Parallel()
	var lastPath, lastMethod, lastAuth string
	var lastBody map[string]any
	executor := checkoutComTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastMethod, lastAuth = r.URL.Path, r.Method, r.Header.Get("authorization")
		lastBody = nil
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &lastBody)
			}
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/customers":
			_, _ = io.WriteString(w, `{"id":"cus_1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/customers/cus_1":
			_, _ = io.WriteString(w, `{"id":"cus_1","email":"a@example.com","instruments":[{"id":"src_1"}]}`)
		case r.Method == http.MethodPatch && r.URL.Path == "/customers/cus_1":
			_, _ = io.WriteString(w, `{}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/customers/cus_1":
			_, _ = io.WriteString(w, ``)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := checkoutComExecute(executor, "checkout_com.create_customer", map[string]any{
		"email":    "a@example.com",
		"name":     "Ada",
		"metadata": map[string]any{"tier": "gold"},
	}, checkoutComTestCredentials)
	if err != nil {
		t.Fatalf("create_customer: %v", err)
	}
	if lastMethod != http.MethodPost || lastAuth != "Bearer test-key" || lastBody["email"] != "a@example.com" || lastBody["name"] != "Ada" {
		t.Fatalf("method=%s auth=%s body=%v", lastMethod, lastAuth, lastBody)
	}
	if out.(map[string]any)["customer_id"] != "cus_1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = checkoutComExecute(executor, "checkout_com.get_customer", map[string]any{"identifier": "cus_1"}, checkoutComTestCredentials)
	if err != nil {
		t.Fatalf("get_customer: %v", err)
	}
	if lastPath != "/customers/cus_1" || out.(map[string]any)["customer"].(map[string]any)["email"] != "a@example.com" {
		t.Fatalf("path=%s out=%#v", lastPath, out)
	}

	out, err = checkoutComExecute(executor, "checkout_com.update_customer", map[string]any{
		"customer_id": "cus_1",
		"name":        "Ada Lovelace",
	}, checkoutComTestCredentials)
	if err != nil {
		t.Fatalf("update_customer: %v", err)
	}
	if lastMethod != http.MethodPatch || lastBody["name"] != "Ada Lovelace" || out.(map[string]any)["updated"] != true {
		t.Fatalf("method=%s body=%v out=%#v", lastMethod, lastBody, out)
	}

	out, err = checkoutComExecute(executor, "checkout_com.delete_customer", map[string]any{"customer_id": "cus_1"}, checkoutComTestCredentials)
	if err != nil {
		t.Fatalf("delete_customer: %v", err)
	}
	if lastMethod != http.MethodDelete || out.(map[string]any)["deleted"] != true {
		t.Fatalf("method=%s out=%#v", lastMethod, out)
	}
}

func TestCheckoutComGetCustomerByEmail(t *testing.T) {
	t.Parallel()
	var requestedPath string
	executor := checkoutComTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requestedPath = r.URL.EscapedPath()
		_, _ = io.WriteString(w, `{"id":"cus_1","email":"a@example.com"}`)
	})

	out, err := checkoutComExecute(executor, "checkout_com.get_customer", map[string]any{"identifier": "a@example.com"}, checkoutComTestCredentials)
	if err != nil {
		t.Fatalf("get_customer by email: %v", err)
	}
	if requestedPath != "/customers/a@example.com" || out.(map[string]any)["customer"].(map[string]any)["id"] != "cus_1" {
		t.Fatalf("path=%s out=%#v", requestedPath, out)
	}
}

func TestCheckoutComInputErrors(t *testing.T) {
	t.Parallel()
	executor := checkoutComTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"checkout_com.get_customer", map[string]any{}},
		{"checkout_com.get_customer", map[string]any{"identifier": "  "}},
		{"checkout_com.update_customer", map[string]any{}},
		{"checkout_com.delete_customer", map[string]any{}},
	} {
		_, err := checkoutComExecute(executor, test.action, test.input, checkoutComTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := checkoutComExecute(executor, "checkout_com.unknown", map[string]any{}, checkoutComTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCheckoutComUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"error_type":"rate_limit"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"error_type":"unauthorized"}`, "provider_error"},
		{http.StatusForbidden, `{"error_type":"forbidden"}`, "provider_error"},
		{http.StatusBadRequest, `{"error_type":"bad_request"}`, "provider_error"},
		{http.StatusInternalServerError, `{"error_type":"server_error"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
		{http.StatusOK, `{"id":"cus_1"}`, "provider_error"},
	}
	for _, test := range tests {
		executor := checkoutComTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := checkoutComExecute(executor, "checkout_com.get_customer", map[string]any{"identifier": "cus_1"}, checkoutComTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestCheckoutComCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := checkoutComTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{
		"",
		"not-json",
		`{}`,
		`{"apiKey":"key"}`,
		`{"apiKey":"key","environment":"prod","prefix":"vkuhvk4v"}`,
		`{"apiKey":"key","environment":"sandbox","prefix":"short"}`,
		`{"apiKey":"key","environment":"sandbox","prefix":"vku_vk4v"}`,
	} {
		_, err := checkoutComExecute(executor, "checkout_com.get_customer", map[string]any{"identifier": "cus_1"}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
