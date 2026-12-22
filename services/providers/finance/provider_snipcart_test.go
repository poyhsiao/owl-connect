package finance

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const snipcartTestCredentials = `{"apiKey":"secret"}`

func newSnipcartTestExecutor(t *testing.T, handler http.HandlerFunc) *SnipcartExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &SnipcartExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestSnipcartActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		action      string
		input       map[string]any
		path        string
		wantQuery   map[string]string
		payload     string
		wrappedName string
	}{
		{
			name:      "list orders",
			action:    "snipcart.list_orders",
			input:     map[string]any{"limit": 10, "status": "Processed", "includeTestOrders": true},
			path:      "/orders",
			wantQuery: map[string]string{"limit": "10", "status": "Processed", "includeTestOrders": "true"},
			payload:   `{"totalItems":1,"offset":0,"limit":10,"items":[{"token":"ord_1"}]}`,
		},
		{
			name:        "get order",
			action:      "snipcart.get_order",
			input:       map[string]any{"token": "ord_1", "includeTestOrders": false},
			path:        "/orders/ord_1",
			wantQuery:   map[string]string{"includeTestOrders": "false"},
			payload:     `{"token":"ord_1"}`,
			wrappedName: "order",
		},
		{
			name:      "list customers",
			action:    "snipcart.list_customers",
			input:     map[string]any{"email": "person@example.com"},
			path:      "/customers",
			wantQuery: map[string]string{"email": "person@example.com"},
			payload:   `{"totalItems":0,"offset":0,"limit":20,"items":[]}`,
		},
		{
			name:        "get customer",
			action:      "snipcart.get_customer",
			input:       map[string]any{"customerId": "cust_1"},
			path:        "/customers/cust_1",
			payload:     `{"id":"cust_1"}`,
			wrappedName: "customer",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newSnipcartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret")); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				for name, want := range test.wantQuery {
					if got := r.URL.Query().Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: snipcartTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if test.wrappedName != "" {
				record := out.(map[string]any)
				if _, ok := record[test.wrappedName].(map[string]any); !ok {
					t.Fatalf("output = %#v, want wrapped %s", record, test.wrappedName)
				}
			}
		})
	}
}

func TestSnipcartInputValidation(t *testing.T) {
	t.Parallel()

	executor := newSnipcartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Snipcart")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"snipcart.get_order", map[string]any{}},
		{"snipcart.get_customer", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: snipcartTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestSnipcartUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"bad request", http.StatusBadRequest, "provider_error", http.StatusBadRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newSnipcartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"upstream failure"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "snipcart.list_orders",
				Credentials: snipcartTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestSnipcartCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newSnipcartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling Snipcart")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "snipcart.list_orders",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestSnipcartUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newSnipcartTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach Snipcart")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "snipcart.create_order",
		Credentials: snipcartTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
