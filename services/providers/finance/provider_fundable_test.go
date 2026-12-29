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

func fundableTestExecutor(t *testing.T, handler http.HandlerFunc) *fundableExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFundableExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fundableExecute(executor *fundableExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFundableGetDealByID(t *testing.T) {
	t.Parallel()
	var method, path, authorization string
	var query map[string][]string
	executor := fundableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		authorization, query = r.Header.Get("Authorization"), r.URL.Query()
		_, _ = io.WriteString(w, `{"success":true,"data":{"id":"deal/1"}}`)
	})

	out, err := fundableExecute(executor, "fundable.get_deal_by_id", map[string]any{
		"id": "deal/1", "include_details": true,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodGet || path != "/deals/deal%2F1" || authorization != "Bearer secret" {
		t.Fatalf("request = %s %s %q", method, path, authorization)
	}
	if query["include_details"][0] != "true" || query["id"] != nil {
		t.Fatalf("query = %#v", query)
	}
	if out.(map[string]any)["data"].(map[string]any)["id"] != "deal/1" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFundableSearchDeals(t *testing.T) {
	t.Parallel()
	var method, path string
	var body []byte
	executor := fundableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"success":true,"data":[]}`)
	})

	out, err := fundableExecute(executor, "fundable.search_deals", map[string]any{"keyword": "AI"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/deals" || string(body) != `{"keyword":"AI"}` {
		t.Fatalf("request = %s %s body=%s", method, path, body)
	}
	if out.(map[string]any)["success"] != true {
		t.Fatalf("output = %#v", out)
	}
}

func TestFundableAllActionRoutes(t *testing.T) {
	t.Parallel()
	paths := map[string]string{}
	executor := fundableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.Method+" "+r.URL.Path] = "ok"
		_, _ = io.WriteString(w, `{"success":true}`)
	})

	actions := []string{
		"fundable.search_deals", "fundable.get_deal_by_id", "fundable.get_deal_investors",
		"fundable.get_company", "fundable.get_company_deals", "fundable.search_company",
		"fundable.search_companies", "fundable.list_investors", "fundable.get_investor_by_identifier",
		"fundable.get_investor_deals", "fundable.search_investors", "fundable.search_people",
		"fundable.get_person", "fundable.get_person_email", "fundable.get_person_phone",
		"fundable.get_person_deals", "fundable.search_person", "fundable.get_alerts",
		"fundable.get_alert_configurations", "fundable.search_locations", "fundable.search_industries",
	}
	for _, action := range actions {
		input := map[string]any{}
		if action == "fundable.get_deal_by_id" || action == "fundable.get_deal_investors" {
			input["id"] = "d1"
		}
		if _, err := fundableExecute(executor, action, input, `{"apiKey":"secret"}`); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
	if len(paths) != len(actions) {
		t.Fatalf("distinct routes = %d, want %d (%#v)", len(paths), len(actions), paths)
	}
}

func TestFundableValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := fundableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	_, err := fundableExecute(executor, "fundable.get_deal_by_id", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = fundableExecute(executor, "fundable.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = fundableExecute(executor, "fundable.get_alerts", nil, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"error":{"message":"rate limit"}}`, "rate_limited"},
		{http.StatusUnauthorized, `{"error":{"code":"INVALID_API_KEY","message":"bad secret"}}`, "authorization_failed"},
		{http.StatusOK, `{"success":false,"error":{"message":"not found"}}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := fundableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := fundableExecute(executor, "fundable.get_alerts", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
