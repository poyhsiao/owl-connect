package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const shortpixelTestCredentials = `{"apiKey":"shortpixel-secret"}`

func newShortpixelTestExecutor(t *testing.T, handler http.HandlerFunc) *shortpixelExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShortpixelExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShortpixelActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		wantPath string
		response string
	}{
		{"shortpixel.get_domain_cdn_usage", "/read-domain-cdn-usage/example.com/shortpixel-secret", `{"Status":{"Code":"2","Message":"OK"},"Email":"a@b.com","APIQuota":100,"UsedCDN":{"2026-01-01":{"Traf":10}},"UsedCredits":{"2026-01-01":{"Paid":1,"Free":2,"Orig":100,"Opt":50}}}`},
		{"shortpixel.add_domain", "/add-domain/example.com/shortpixel-secret", `{"Status":{"Code":"2","Message":"OK"},"Domain":"example.com"}`},
		{"shortpixel.set_domain", "/set-domain/example.com/shortpixel-secret", `{"Status":{"Code":"2","Message":"OK"},"Domain":"example.com"}`},
		{"shortpixel.revoke_domain", "/revoke-domain/example.com/shortpixel-secret", `{"Status":{"Code":"2","Message":"OK"},"Domain":"example.com"}`},
		{"shortpixel.purge_domain_storage", "/purge-storage-bulk/shortpixel-secret/example.com", `{"Status":{"Code":"2","Message":"OK"}}`},
		{"shortpixel.purge_domain_cache", "/purge-cdn-cache-bulk/shortpixel-secret/example.com", `{"Status":{"Code":"2","Message":"OK"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShortpixelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shortpixelTestCredentials, Input: map[string]any{"domain": "example.com"},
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

func TestShortpixelValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShortpixelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"Status":{"Code":"1","Message":"shortpixel-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortpixel.add_domain", Credentials: `bad`, Input: map[string]any{"domain": "example.com"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortpixel.add_domain", Credentials: shortpixelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortpixel.add_domain", Credentials: shortpixelTestCredentials, Input: map[string]any{"domain": "example.com"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shortpixel-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortpixel.unknown", Credentials: shortpixelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	statusErr := newShortpixelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Status":{"Code":"1","Message":"shortpixel-secret invalid domain"}}`))
	})
	_, err = statusErr.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortpixel.add_domain", Credentials: shortpixelTestCredentials, Input: map[string]any{"domain": "example.com"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newShortpixelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"Status":{"Code":"1","Message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortpixel.add_domain", Credentials: shortpixelTestCredentials, Input: map[string]any{"domain": "example.com"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
