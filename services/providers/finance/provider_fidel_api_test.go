package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fidelAPITestExecutor(t *testing.T, handler http.HandlerFunc) *fidelAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFidelAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fidelAPIExecute(executor *fidelAPIExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFidelAPIExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  map[string]string
		body   string
	}{
		{"fidel_api.list_brands", map[string]any{"limit": 2, "name": "Acme"}, "/brands", map[string]string{"limit": "2", "name": "Acme"}, `{"items":[{"id":"b1","name":"Acme"}],"count":1,"last":"cur"}`},
		{"fidel_api.get_brand", map[string]any{"brandId": "b/1"}, "/brands/b%2F1", nil, `{"items":[{"id":"b/1","name":"Acme"}]}`},
		{"fidel_api.list_cards", map[string]any{"programId": "p1"}, "/programs/p1/cards", nil, `{"items":[{"id":"c1"}]}`},
		{"fidel_api.get_card", map[string]any{"cardId": "c1"}, "/cards/c1", nil, `{"items":[{"id":"c1","lastNumbers":"1234"}]}`},
		{"fidel_api.list_transactions", map[string]any{"programId": "p1", "from": "2024-01-01"}, "/programs/p1/transactions", map[string]string{"from": "2024-01-01"}, `{"items":[{"id":"t1","amount":12.5}]}`},
		{"fidel_api.get_transaction", map[string]any{"transactionId": "t1"}, "/transactions/t1", nil, `{"items":[{"id":"t1","amount":12.5}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, apiKey string
			var query url.Values
			executor := fidelAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, apiKey, query = r.Method, r.URL.EscapedPath(), r.Header.Get("Fidel-Key"), r.URL.Query()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			})

			out, err := fidelAPIExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != http.MethodGet || path != tc.path || apiKey != "secret" {
				t.Fatalf("request = %s %s apiKey=%q", method, path, apiKey)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %#v", out)
			}
			if tc.action == "fidel_api.list_brands" && record["nextCursor"] != "cur" {
				t.Fatalf("nextCursor = %#v", record["nextCursor"])
			}
			key := strings.TrimPrefix(tc.action, "fidel_api.list_")
			if key == "brands" || key == "cards" || key == "transactions" {
				if items, ok := record[key].([]any); !ok || len(items) != 1 {
					t.Fatalf("output %s = %#v", key, record[key])
				}
			} else {
				key := strings.TrimPrefix(tc.action, "fidel_api.get_")
				if item, ok := record[key].(map[string]any); !ok || item["id"] == nil {
					t.Fatalf("output %s = %#v", key, record[key])
				}
			}
		})
	}
}

func TestFidelAPIExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := fidelAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"fidel_api.unknown", nil, contract.ErrActionNotFound.Code},
		{"fidel_api.get_brand", nil, contract.ErrInvalidInput.Code},
		{"fidel_api.list_cards", nil, contract.ErrInvalidInput.Code},
		{"fidel_api.get_card", nil, contract.ErrInvalidInput.Code},
		{"fidel_api.list_transactions", nil, contract.ErrInvalidInput.Code},
		{"fidel_api.get_transaction", nil, contract.ErrInvalidInput.Code},
		{"fidel_api.list_brands", map[string]any{"limit": 0}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := fidelAPIExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFidelAPIExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := fidelAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad secret"}}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := fidelAPIExecute(executor, "fidel_api.list_brands", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := fidelAPIExecute(executor, "fidel_api.list_brands", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := fidelAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = fidelAPIExecute(rateLimited, "fidel_api.list_brands", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
