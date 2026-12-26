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

func daffyTestExecutor(t *testing.T, handler http.HandlerFunc) *daffyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDaffyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func daffyExecute(executor *daffyExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestDaffyExecutorReads(t *testing.T) {
	t.Parallel()
	var requests []string
	var apiKey string
	executor := daffyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		apiKey = r.Header.Get("X-API-Key")
		if strings.HasSuffix(r.URL.Path, "/causes") {
			_, _ = io.WriteString(w, `[{"id":1}]`)
			return
		}
		if strings.Contains(r.URL.Path, "/non_profits") || strings.Contains(r.URL.Path, "/contributions") ||
			r.URL.Path == "/donations" || r.URL.Path == "/users/1/donations" {
			_, _ = io.WriteString(w, `{"items":[{"id":1}],"meta":{"page":1}}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":1,"name":"Ada"}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := daffyExecute(executor, "daffy.get_current_user", nil, credentials)
	if err != nil {
		t.Fatalf("current user: %v", err)
	}
	if out.(map[string]any)["user"].(map[string]any)["name"] != "Ada" {
		t.Fatalf("output = %#v", out)
	}
	if _, err := daffyExecute(executor, "daffy.get_user", map[string]any{"username": "ada"}, credentials); err != nil {
		t.Fatalf("get_user: %v", err)
	}
	if _, err := daffyExecute(executor, "daffy.get_balance", nil, credentials); err != nil {
		t.Fatalf("balance: %v", err)
	}
	if _, err := daffyExecute(executor, "daffy.list_user_causes", map[string]any{"userId": float64(1)}, credentials); err != nil {
		t.Fatalf("causes: %v", err)
	}
	if _, err := daffyExecute(executor, "daffy.search_nonprofits", map[string]any{"query": "food", "page": float64(2)}, credentials); err != nil {
		t.Fatalf("search: %v", err)
	}
	if _, err := daffyExecute(executor, "daffy.get_nonprofit", map[string]any{"ein": "12-3456789"}, credentials); err != nil {
		t.Fatalf("nonprofit: %v", err)
	}
	if _, err := daffyExecute(executor, "daffy.list_contributions", nil, credentials); err != nil {
		t.Fatalf("contributions: %v", err)
	}
	if _, err := daffyExecute(executor, "daffy.list_donations", nil, credentials); err != nil {
		t.Fatalf("donations: %v", err)
	}
	if _, err := daffyExecute(executor, "daffy.list_user_donations", map[string]any{"userId": float64(1)}, credentials); err != nil {
		t.Fatalf("user donations: %v", err)
	}
	out, err = daffyExecute(executor, "daffy.get_user_donation", map[string]any{"userId": float64(1), "donationId": "don-1"}, credentials)
	if err != nil {
		t.Fatalf("get_user_donation: %v", err)
	}
	if out.(map[string]any)["donation"].(map[string]any)["name"] != "Ada" {
		t.Fatalf("output = %#v", out)
	}
	if apiKey != "secret" {
		t.Fatalf("apiKey = %q", apiKey)
	}
	if len(requests) != 10 {
		t.Fatalf("requests = %v", requests)
	}
}

func TestDaffyExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := daffyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"daffy.get_user", map[string]any{}},
		{"daffy.get_user", map[string]any{"username": ".."}},
		{"daffy.get_nonprofit", map[string]any{}},
		{"daffy.get_user_donation", map[string]any{"userId": float64(1)}},
		{"daffy.list_user_causes", map[string]any{}},
		{"daffy.unknown", nil},
	} {
		_, err := daffyExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "daffy.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestDaffyExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := daffyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := daffyExecute(executor, "daffy.get_current_user", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDaffyExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"error":"bad secret"}`, "provider_error"},
		{http.StatusNotFound, `{"detail":"missing"}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := daffyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := daffyExecute(executor, "daffy.get_current_user", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
