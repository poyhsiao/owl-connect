package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const plainTestCredentials = `{"apiKey":"plain-secret"}`

func newPlainTestExecutor(t *testing.T, handler http.HandlerFunc) *plainExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlainExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

const plainCustomerJSON = `{"id":"c1","externalId":"ext1","fullName":"Alice","email":{"email":"alice@example.com","isVerified":true},"createdAt":{"iso8601":"2026-01-01"},"updatedAt":{"iso8601":"2026-01-02"}}`

func TestPlainActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantOp   string
		response string
		check    func(t *testing.T, out any)
	}{
		{
			action: "plain.get_customer_by_email", input: map[string]any{"email": "alice@example.com"},
			wantOp: "GetCustomerByEmail", response: `{"data":{"customerByEmail":` + plainCustomerJSON + `}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["customer"].(map[string]any)["email"] != "alice@example.com" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "plain.get_customer_by_external_id", input: map[string]any{"externalId": "ext1"},
			wantOp: "GetCustomerByExternalId", response: `{"data":{"customerByExternalId":` + plainCustomerJSON + `}}`,
		},
		{
			action: "plain.search_customers", input: map[string]any{"term": "Alice"},
			wantOp:   "SearchCustomers",
			response: `{"data":{"searchCustomers":{"edges":[{"node":` + plainCustomerJSON + `}],"pageInfo":{"hasNextPage":false}}}}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["customers"].([]any)) != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "plain.upsert_customer",
			input: map[string]any{
				"identifier": map[string]any{"emailAddress": "alice@example.com"},
				"onCreate":   map[string]any{"fullName": "Alice", "email": "alice@example.com"},
				"onUpdate":   map[string]any{"fullName": "Alice"},
			},
			wantOp:   "UpsertCustomer",
			response: `{"data":{"upsertCustomer":{"result":"created","customer":` + plainCustomerJSON + `}}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["result"] != "created" {
					t.Fatalf("out = %v", out)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPlainTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer plain-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode: %v", err)
				}
				if body["operationName"] != tc.wantOp {
					t.Errorf("operationName = %v, want %s", body["operationName"], tc.wantOp)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: plainTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPlainErrors(t *testing.T) {
	t.Parallel()
	executor := newPlainTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"message":"bad plain-secret"}]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plain.get_customer_by_email", Credentials: plainTestCredentials,
		Input: map[string]any{"email": "a@b.com"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "plain-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "plain.get_customer_by_email"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plain.upsert_customer", Credentials: plainTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plain.unknown", Credentials: plainTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
