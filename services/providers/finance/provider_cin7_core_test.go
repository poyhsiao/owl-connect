package finance

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cin7CoreTestCredentials = `{"apiKey":"test-key","accountId":"acct-1"}`

func newCin7CoreTestExecutor(t *testing.T, handler http.HandlerFunc) *cin7CoreExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCin7CoreExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCin7CoreGetCurrentAccount(t *testing.T) {
	t.Parallel()

	executor := newCin7CoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/me" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("api-auth-accountid") != "acct-1" || r.Header.Get("api-auth-applicationkey") != "test-key" {
			t.Errorf("headers = %v", r.Header)
		}
		_, _ = io.WriteString(w, `{"Company":"Acme","Currency":"USD"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cin7_core.get_current_account",
		Credentials: cin7CoreTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_current_account: %v", err)
	}
	if out.(map[string]any)["account"].(map[string]any)["Company"] != "Acme" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestCin7CoreListCustomers(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newCin7CoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/customer" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"CustomerList":[{"ID":"c1"}],"Total":"12","Page":2}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cin7_core.list_customers",
		Input: map[string]any{
			"page":              float64(2),
			"includeDeprecated": true,
			"name":              "Acme",
		},
		Credentials: cin7CoreTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_customers: %v", err)
	}
	if gotQuery.Get("Page") != "2" || gotQuery.Get("IncludeDeprecated") != "true" || gotQuery.Get("Name") != "Acme" {
		t.Errorf("query = %v", gotQuery)
	}
	payload := out.(map[string]any)
	if payload["total"] != 12 || payload["page"] != 2 {
		t.Fatalf("payload = %#v", payload)
	}
	if len(payload["customers"].([]any)) != 1 {
		t.Fatalf("customers = %#v", payload["customers"])
	}
}

func TestCin7CoreGetCustomerNotFound(t *testing.T) {
	t.Parallel()

	executor := newCin7CoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"CustomerList":[]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cin7_core.get_customer",
		Input:       map[string]any{"id": "missing"},
		Credentials: cin7CoreTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusNotFound)
}

func TestCin7CoreInputErrors(t *testing.T) {
	t.Parallel()

	executor := newCin7CoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing customer id", "cin7_core.get_customer", map[string]any{}},
		{"missing product id", "cin7_core.get_product", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: cin7CoreTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestCin7CoreUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newCin7CoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"Message":"boom test-key acct-1"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cin7_core.list_products",
		Credentials: cin7CoreTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "test-key") || strings.Contains(got, "acct-1") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}

func TestCin7CoreShortNumericAccountIDKeepsProxyJSONValid(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"quantity":1,"url":"https://inventory.dearsystems.com/me?api-auth-accountid=1"}`)
	})
	proxy := NewCin7CoreProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/me", Credentials: `{"apiKey":"test-key","accountId":"1"}`,
	})
	if err != nil {
		t.Fatalf("Proxy() error = %v", err)
	}
	if strings.Contains(string(response.Body), "api-auth-accountid=1") || !strings.Contains(string(response.Body), "api-auth-accountid=[REDACTED]") {
		t.Fatalf("body = %q", response.Body)
	}
	var payload map[string]any
	if err := json.Unmarshal(response.Body, &payload); err != nil {
		t.Fatalf("body is not valid JSON: %v (%s)", err, response.Body)
	}
}

func TestCin7CoreLongNumericAccountIDKeepsProxyJSONValid(t *testing.T) {
	t.Parallel()

	const accountID = "123456789012345678901234567890"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"quantity":`+accountID+`,"account":"`+accountID+`","url":"https://inventory.dearsystems.com/me?api-auth-accountid=`+accountID+`"}`)
	})
	proxy := NewCin7CoreProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/me", Credentials: `{"apiKey":"test-key","accountId":"` + accountID + `"}`,
	})
	if err != nil {
		t.Fatalf("Proxy() error = %v", err)
	}
	body := string(response.Body)
	if strings.Contains(body, "api-auth-accountid="+accountID) || strings.Contains(body, `"`+accountID+`"`) || !strings.Contains(body, "api-auth-accountid=[REDACTED]") || !strings.Contains(body, `"account":"[REDACTED]"`) {
		t.Fatalf("account ID was not redacted: %s", body)
	}
	if !strings.Contains(body, `"quantity":`+accountID) {
		t.Fatalf("numeric value was altered: %s", body)
	}
	var payload map[string]any
	if err := json.Unmarshal(response.Body, &payload); err != nil {
		t.Fatalf("body is not valid JSON: %v (%s)", err, body)
	}
}

type cin7CoreErrorTransport struct{ err error }

func (t cin7CoreErrorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, t.err
}

func TestCin7CoreRedactsCredentialsFromTransportError(t *testing.T) {
	t.Parallel()

	executor := NewCin7CoreExecutor()
	executor.client = &http.Client{Transport: cin7CoreErrorTransport{
		err: errors.New("failed with key test-key and account acct-1"),
	}}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cin7_core.get_current_account", Credentials: cin7CoreTestCredentials,
	})
	if err == nil {
		t.Fatal("expected a transport error")
	}
	if strings.Contains(err.Error(), "test-key") || strings.Contains(err.Error(), "acct-1") {
		t.Fatalf("transport error leaked credentials: %v", err)
	}
}

func TestCin7CoreProxyRedactsEchoedCredentials(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("api-auth-applicationkey") != "test-key" || r.Header.Get("api-auth-accountid") != "acct-1" {
			t.Errorf("headers = %v", r.Header)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"key":"test-key","account":"acct-1","url":"https://inventory.dearsystems.com/me?api-auth-accountid=acct-1"}`)
	})
	proxy := NewCin7CoreProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/me", Credentials: cin7CoreTestCredentials,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if response.Status != http.StatusAccepted {
		t.Errorf("status = %d, want %d", response.Status, http.StatusAccepted)
	}
	if strings.Contains(string(response.Body), "test-key") || strings.Contains(string(response.Body), "acct-1") {
		t.Fatalf("credentials leaked in response: %s", response.Body)
	}
}

func TestCin7CoreCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCin7CoreTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`, `{"apiKey":"k"}`, `{"apiKey":"k","accountId":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "cin7_core.get_current_account", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCin7CoreUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewCin7CoreExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cin7_core.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
