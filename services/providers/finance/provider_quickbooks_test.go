package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const quickbooksTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newQuickBooksTestExecutor(t *testing.T, handler http.HandlerFunc) *QuickBooksExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQuickBooksExecutor()
	executor.client, executor.productionURL, executor.sandboxURL = server.Client(), server.URL, server.URL
	return executor
}

func TestQuickBooksActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "quickbooks.get_account", input: map[string]any{"id": "sample"}},
		{action: "quickbooks.get_attachment", input: map[string]any{"id": "sample"}},
		{action: "quickbooks.batch", input: map[string]any{"items": []any{"x"}}},
		{action: "quickbooks.create_account", input: map[string]any{"body": map[string]any{"x": "y"}}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newQuickBooksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: quickbooksTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestQuickBooksTokenExchange(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" {
				t.Errorf("unexpected token exchange form: %v", r.Form)
			}
			id, secret, ok := r.BasicAuth()
			if !ok || id != "client-id" || secret != "client-secret" {
				t.Errorf("unexpected basic auth: %q %q", id, secret)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"minted-secret"}`))
			return
		}
		if r.Header.Get("authorization") != "Bearer minted-secret" {
			t.Errorf("missing exchanged bearer auth: %q", r.Header.Get("authorization"))
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	executor := NewQuickBooksExecutor()
	executor.client, executor.productionURL, executor.sandboxURL = server.Client(), server.URL, server.URL
	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "quickbooks.get_account",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + server.URL + `/oauth/token"}`,
		Input:       map[string]any{"id": "sample"},
	})
	if err != nil {
		t.Fatalf("token exchange Execute failed: %v", err)
	}
	record, ok := result.(map[string]any)
	if !ok || record["ok"] != true {
		t.Fatalf("token exchange result = %#v", result)
	}

	badServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_description":"client-secret rejected"}`))
	})
	bad := NewQuickBooksExecutor()
	bad.client, bad.productionURL, bad.sandboxURL = badServer.Client(), badServer.URL, badServer.URL
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "quickbooks.get_account",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + badServer.URL + `/oauth/token"}`,
		Input:       map[string]any{"id": "sample"},
	})
	if err == nil || strings.Contains(err.Error(), "client-secret") {
		t.Fatalf("token exchange error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

// BDD local-oauth.feature scenario 37: the saved QuickBooks environment selects
// the production or sandbox API host and rejects unsupported values.
func TestQuickBooksEnvironmentSelectsAPIHost(t *testing.T) {
	t.Parallel()
	var requested string
	executor := NewQuickBooksExecutor()
	executor.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requested = r.URL.String()
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"content-type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Request:    r,
		}, nil
	})}

	cases := []struct {
		name        string
		credentials string
		host        string
	}{
		{
			name:        "default production",
			credentials: `{"accessToken":"test-secret","tokenType":"Bearer"}`,
			host:        "https://quickbooks.api.intuit.com",
		},
		{
			name:        "explicit production",
			credentials: `{"accessToken":"test-secret","tokenType":"Bearer","environment":" Production "}`,
			host:        "https://quickbooks.api.intuit.com",
		},
		{
			name:        "sandbox",
			credentials: `{"accessToken":"test-secret","tokenType":"Bearer","environment":"sandbox"}`,
			host:        "https://sandbox-quickbooks.api.intuit.com",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requested = ""
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "quickbooks.get_account",
				Credentials: tc.credentials,
				Input:       map[string]any{"id": "sample"},
			})
			if err != nil {
				t.Fatalf("Execute failed: %v", err)
			}
			if want := tc.host + "/v3/company/get-account"; !strings.HasPrefix(requested, want) {
				t.Fatalf("requested URL = %q, want prefix %q", requested, want)
			}
		})
	}

	requested = ""
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "quickbooks.get_account",
		Credentials: `{"accessToken":"test-secret","tokenType":"Bearer","environment":"staging"}`,
		Input:       map[string]any{"id": "sample"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if requested != "" {
		t.Fatalf("unsupported environment still made a request: %q", requested)
	}
}

func TestQuickBooksValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newQuickBooksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbooks.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbooks.get_account", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbooks.batch", Credentials: quickbooksTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbooks" + ".unknown", Credentials: quickbooksTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQuickBooksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbooks.get_account", Credentials: quickbooksTestCredentials, Input: map[string]any{"id": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newQuickBooksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "quickbooks.get_account", Credentials: quickbooksTestCredentials, Input: map[string]any{"id": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
