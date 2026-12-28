package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const vatlayerTestCredentials = `{"apiKey":"vatlayer-secret"}`

func newVatlayerTestExecutor(t *testing.T, handler http.HandlerFunc) *vatlayerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVatlayerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestVatlayerActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, wantQuery, response string
		input                             map[string]any
	}{
		{action: "vatlayer.validate_vat_number", path: "/validate", wantQuery: "vat_number=GB123", response: `{"valid":true}`,
			input: map[string]any{"vatNumber": "GB123"}},
		{action: "vatlayer.get_rate", path: "/rate", wantQuery: "country_code=GB", response: `{"rates":{"GB":20}}`,
			input: map[string]any{"countryCode": "gb"}},
		{action: "vatlayer.list_rates", path: "/rate_list", response: `{"rates":{"US":0}}`},
		{action: "vatlayer.calculate_price", path: "/price", wantQuery: "amount=100", response: `{"price":120}`,
			input: map[string]any{"amount": 100, "useClientIp": true, "incl": true}},
		{action: "vatlayer.list_types", path: "/types", response: `{"types":[]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVatlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.path)
				}
				if got := r.URL.Query().Get("access_key"); got != "vatlayer-secret" {
					t.Errorf("access_key = %q", got)
				}
				if tc.wantQuery != "" && !strings.Contains(r.URL.RawQuery, tc.wantQuery) {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: vatlayerTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestVatlayerValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVatlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":false,"error":{"code":101,"type":"invalid_access_key","info":"invalid vatlayer-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vatlayer.list_types", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vatlayer.list_types", Credentials: vatlayerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "vatlayer-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vatlayer.get_rate", Credentials: vatlayerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vatlayer.calculate_price", Credentials: vatlayerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vatlayer.unknown", Credentials: vatlayerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newVatlayerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":false,"error":{"code":104,"type":"usage_limit_reached","info":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vatlayer.list_types", Credentials: vatlayerTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
