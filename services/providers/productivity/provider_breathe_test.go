package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const breatheTestCredentials = `{"apiKey":"breathe-key"}`

func newBreatheTestExecutor(t *testing.T, handler http.HandlerFunc) *breatheExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBreatheExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func breatheExecute(executor *breatheExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBreatheActions(t *testing.T) {
	t.Parallel()

	var method, path, apiKey string
	var query url.Values
	response := `{}`
	executor := newBreatheTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, apiKey, query = r.Method, r.URL.Path, r.Header.Get("X-API-KEY"), r.URL.Query()
		_, _ = io.WriteString(w, response)
	})

	response = `{"employees":[{"id":1,"name":"Ada"}],"meta":{"page":2}}`
	out, err := breatheExecute(executor, "breathe.list_employees", map[string]any{
		"page":      float64(2),
		"perPage":   float64(25),
		"filter":    "hr",
		"rotacloud": true,
	}, breatheTestCredentials)
	if err != nil {
		t.Fatalf("list_employees: %v", err)
	}
	if method != http.MethodGet || path != "/employees" || apiKey != "breathe-key" {
		t.Fatalf("request = %s %s key=%s", method, path, apiKey)
	}
	for key, want := range map[string]string{"page": "2", "per_page": "25", "filter": "hr", "rotacloud": "true"} {
		if got := query.Get(key); got != want {
			t.Fatalf("query[%s] = %q, want %q", key, got, want)
		}
	}
	if len(out.(map[string]any)["employees"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	response = `{"employee":{"id":7,"name":"Ada"}}`
	out, err = breatheExecute(executor, "breathe.get_employee", map[string]any{"employeeId": float64(7)}, breatheTestCredentials)
	if err != nil {
		t.Fatalf("get_employee: %v", err)
	}
	if path != "/employees/7" || out.(map[string]any)["employee"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("get_employee = %s %#v", path, out)
	}

	response = `{"data":[{"id":1,"name":"Engineering"}]}`
	out, err = breatheExecute(executor, "breathe.list_departments", map[string]any{"page": float64(1)}, breatheTestCredentials)
	if err != nil {
		t.Fatalf("list_departments: %v", err)
	}
	if path != "/departments" || len(out.(map[string]any)["departments"].([]any)) != 1 {
		t.Fatalf("list_departments = %s %#v", path, out)
	}

	response = `{"locations":[{"id":1,"name":"London"}]}`
	if _, err := breatheExecute(executor, "breathe.list_locations", nil, breatheTestCredentials); err != nil {
		t.Fatalf("list_locations: %v", err)
	}
	if path != "/locations" {
		t.Fatalf("list_locations path = %s", path)
	}

	response = `{"account":{"id":9,"name":"Acme","domain":"acme"}}`
	out, err = breatheExecute(executor, "breathe.get_account", nil, breatheTestCredentials)
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if path != "/account" || out.(map[string]any)["account"].(map[string]any)["id"] != float64(9) {
		t.Fatalf("get_account = %s %#v", path, out)
	}
}

func TestBreatheInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBreatheTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, input := range []map[string]any{{}, {"employeeId": float64(0)}, {"employeeId": float64(-1)}, {"employeeId": float64(1.5)}, {"employeeId": "1"}} {
		_, err := breatheExecute(executor, "breathe.get_employee", input, breatheTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := breatheExecute(executor, "breathe.unknown", nil, breatheTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBreatheUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"server error", http.StatusInternalServerError, `oops`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error"},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBreatheTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := breatheExecute(executor, "breathe.get_account", nil, breatheTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestBreatheUpstreamErrorsRedactSecret(t *testing.T) {
	t.Parallel()

	executor := newBreatheTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid breathe-key"}`)
	})
	_, err := breatheExecute(executor, "breathe.get_account", nil, breatheTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "breathe-key") {
		t.Fatalf("upstream error leaked credential: %v", err)
	}
}

func TestBreatheInvalidPayload(t *testing.T) {
	t.Parallel()

	for _, body := range []string{`[]`, `{"employees":"nope"}`, `{"employees":[1]}`, `not json`} {
		executor := newBreatheTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		})
		_, err := breatheExecute(executor, "breathe.list_employees", nil, breatheTestCredentials)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestBreatheCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBreatheTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "  ", "not json", `{"apiKey":"  "}`} {
		_, err := breatheExecute(executor, "breathe.get_account", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBreatheQueryIdentity(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := newBreatheTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"account":{"id":9,"name":"Acme"}}`)
	})
	identity, err := executor.QueryIdentity(context.Background(), breatheTestCredentials)
	if err != nil || identity != "9" {
		t.Fatalf("identity = %q, err = %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), breatheTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
