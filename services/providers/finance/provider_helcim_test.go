package finance

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const helcimTestCredentials = `{"apiKey":"hel_secret"}`

func newHelcimTestExecutor(t *testing.T, handler http.HandlerFunc) *helcimExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHelcimExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHelcimCustomerActions(t *testing.T) {
	t.Parallel()

	var seen []string
	var body map[string]any
	executor := newHelcimTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("api-token") != "hel_secret" {
			t.Errorf("api-token = %q", r.Header.Get("api-token"))
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		_, _ = io.WriteString(w, `{"id":"cust_1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helcim.list_customers", Credentials: helcimTestCredentials,
		Input: map[string]any{"includeCards": true, "page": 2},
	})
	if err != nil || out.(map[string]any)["customers"].(map[string]any)["id"] != "cust_1" {
		t.Fatalf("list_customers = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helcim.create_customer", Credentials: helcimTestCredentials,
		Input: map[string]any{"contactName": "Ada", "customerCode": "ada"},
	})
	if err != nil || out.(map[string]any)["customer"].(map[string]any)["id"] != "cust_1" {
		t.Fatalf("create_customer = %#v, %v", out, err)
	}
	if body["contactName"] != "Ada" {
		t.Fatalf("body = %#v", body)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helcim.update_customer", Credentials: helcimTestCredentials,
		Input: map[string]any{"customerId": "cust 1", "contactName": "Grace"},
	})
	if err != nil {
		t.Fatalf("update_customer: %v", err)
	}
	if _, ok := body["customerId"]; ok || body["contactName"] != "Grace" {
		t.Fatalf("body = %#v", body)
	}
	if len(seen) != 3 || !strings.Contains(seen[0], "includeCards=yes") ||
		seen[1] != "POST /customers" || seen[2] != "PUT /customers/cust%201" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHelcimValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHelcimTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad hel_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helcim.create_customer", Credentials: helcimTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helcim.get_customer", Credentials: helcimTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "helcim.list_customers", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helcim.list_customers", Credentials: helcimTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hel_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helcim.unknown", Credentials: helcimTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
