package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fullenrichTestExecutor(t *testing.T, handler http.HandlerFunc) *fullenrichExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFullenrichExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fullenrichExecute(executor *fullenrichExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFullenrichCreditBalance(t *testing.T) {
	t.Parallel()
	var path, authorization string
	executor := fullenrichTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.Path, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"balance":125}`)
	})

	out, err := fullenrichExecute(executor, "fullenrich.get_credit_balance", nil, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/account/credits" || authorization != "Bearer secret" {
		t.Fatalf("request = %s %q", path, authorization)
	}
	if out.(map[string]any)["balance"] != float64(125) {
		t.Fatalf("output = %#v", out)
	}
}

func TestFullenrichLookupPerson(t *testing.T) {
	t.Parallel()
	var body []byte
	executor := fullenrichTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/people/lookup" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"people":[{"email":"a@b.co"}],"metadata":{"credits":1}}`)
	})

	out, err := fullenrichExecute(executor, "fullenrich.lookup_person", map[string]any{
		"person_name":    "Ada Lovelace",
		"company_domain": "example.com",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if string(body) != `{"company_domain":"example.com","person_name":"Ada Lovelace"}` {
		t.Fatalf("body = %s", body)
	}
	if len(out.(map[string]any)["people"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
}

func TestFullenrichLookupCompany(t *testing.T) {
	t.Parallel()
	executor := fullenrichTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/company/lookup" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"companies":[{"name":"ACME"}]}`)
	})

	out, err := fullenrichExecute(executor, "fullenrich.lookup_company", map[string]any{"domain": "acme.com"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if out.(map[string]any)["companies"].([]any)[0].(map[string]any)["name"] != "ACME" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFullenrichValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := fullenrichTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"fullenrich.lookup_person", nil},
		{"fullenrich.lookup_person", map[string]any{"person_name": "Ada"}},
		{"fullenrich.lookup_company", nil},
	} {
		_, err := fullenrichExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := fullenrichExecute(executor, "fullenrich.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = fullenrichExecute(executor, "fullenrich.get_credit_balance", nil, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"rate limited"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"invalid"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := fullenrichTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := fullenrichExecute(executor, "fullenrich.get_credit_balance", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
