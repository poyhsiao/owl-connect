package finance

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const brexTestCredentials = `{"apiKey":"test-key"}`

func brexTestExecutor(t *testing.T, handler http.HandlerFunc) *brexExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBrexExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func brexExecute(executor *brexExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBrexActions(t *testing.T) {
	t.Parallel()
	var lastPath, lastAuth string
	var lastQuery url.Values
	executor := brexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastAuth = r.URL.Path, r.URL.Query(), r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v2/users/me":
			_, _ = io.WriteString(w, `{"id":"u1","first_name":"Ada","last_name":"Lovelace","email":"ada@example.com","status":"ACTIVE","manager_id":null,"remote_display_id":"rd1"}`)
		case "/v2/company":
			_, _ = io.WriteString(w, `{"id":"c1","legal_name":"Acme Inc","account_type":"COMPANY"}`)
		case "/v2/users":
			_, _ = io.WriteString(w, `{"items":[{"id":"u1","first_name":"Ada","last_name":"Lovelace","email":"ada@example.com"}],"next_cursor":"next-1"}`)
		case "/v2/accounts/card":
			_, _ = io.WriteString(w, `[{"id":"card-1","status":"ACTIVE","current_balance":{"amount":1250,"currency":"USD"},"available_balance":{"amount":1000,"currency":"USD"},"account_limit":{"amount":5000,"currency":"USD"},"current_statement_period":{"start_date":"2026-01-01","end_date":"2026-01-31"}}]`)
		case "/v2/transactions/card/primary":
			_, _ = io.WriteString(w, `{"items":[{"id":"t1","description":"Coffee","amount":{"amount":450,"currency":"USD"},"initiated_at_date":"2026-01-02","posted_at_date":"2026-01-03","type":"CARD","card_id":"card-1","expense_id":"e1","merchant":{"raw_descriptor":"COFFEE SHOP"}}],"next_cursor":null}`)
		case "/v1/expenses":
			_, _ = io.WriteString(w, `{"items":[{"id":"e1","memo":"Lunch","status":"APPROVED","payment_status":"PAID","category":"Meals","user_id":"u1","budget_id":"b1","merchant":{"raw_descriptor":"DELI"},"purchased_at":"2026-01-04","updated_at":"2026-01-05","billing_amount":{"amount":1500,"currency":"USD"},"original_amount":{"amount":1600,"currency":"USD"},"purchased_amount":{"amount":1500,"currency":"USD"}}],"next_cursor":"exp-next"}`)
		case "/v1/expenses/e1":
			_, _ = io.WriteString(w, `{"id":"e1","memo":"Lunch","billing_amount":{"amount":1500,"currency":"USD"}}`)
		case "/v2/budgets":
			_, _ = io.WriteString(w, `{"items":[{"budget_id":"b1","account_id":"a1","name":"Travel","description":null,"parent_budget_id":null,"owner_user_ids":["u1","u2"],"period_recurrence_type":"MONTHLY","start_date":"2026-01-01","end_date":null,"amount":{"amount":100000,"currency":"USD"},"spend_budget_status":"ACTIVE","limit_type":"HARD"}],"next_cursor":null}`)
		case "/v2/budgets/b1":
			_, _ = io.WriteString(w, `{"budget_id":"b1","account_id":"a1","name":"Travel","owner_user_ids":[],"period_recurrence_type":"MONTHLY","spend_budget_status":"ACTIVE"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := brexExecute(executor, "brex.get_current_user", map[string]any{}, brexTestCredentials)
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if lastPath != "/v2/users/me" || lastAuth != "Bearer test-key" {
		t.Fatalf("request = %s auth=%q", lastPath, lastAuth)
	}
	user := out.(map[string]any)["user"].(map[string]any)
	if user["id"] != "u1" || user["firstName"] != "Ada" || user["remoteDisplayId"] != "rd1" {
		t.Fatalf("user = %#v", user)
	}
	if _, ok := user["managerId"]; ok {
		t.Fatalf("null managerId should be compacted: %#v", user)
	}

	out, err = brexExecute(executor, "brex.get_company", map[string]any{}, brexTestCredentials)
	if err != nil {
		t.Fatalf("get_company: %v", err)
	}
	company := out.(map[string]any)["company"].(map[string]any)
	if company["legalName"] != "Acme Inc" || company["accountType"] != "COMPANY" {
		t.Fatalf("company = %#v", company)
	}

	out, err = brexExecute(executor, "brex.list_users", map[string]any{
		"cursor":          "c1",
		"limit":           float64(10),
		"email":           "ada@example.com",
		"remoteDisplayId": "rd1",
		"expand":          []any{"a", "b"},
	}, brexTestCredentials)
	if err != nil {
		t.Fatalf("list_users: %v", err)
	}
	if lastQuery.Get("cursor") != "c1" || lastQuery.Get("limit") != "10" || lastQuery.Get("email") != "ada@example.com" ||
		lastQuery.Get("remote_display_id") != "rd1" || len(lastQuery["expand[]"]) != 2 {
		t.Fatalf("query = %v", lastQuery)
	}
	if out.(map[string]any)["nextCursor"] != "next-1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = brexExecute(executor, "brex.list_card_accounts", map[string]any{}, brexTestCredentials)
	if err != nil {
		t.Fatalf("list_card_accounts: %v", err)
	}
	card := out.(map[string]any)["items"].([]any)[0].(map[string]any)
	if card["currentBalanceAmount"] != int64(1250) || card["statementStartDate"] != "2026-01-01" {
		t.Fatalf("card = %#v", card)
	}

	out, err = brexExecute(executor, "brex.list_primary_card_transactions", map[string]any{
		"userIds":       []any{"u1"},
		"postedAtStart": "2026-01-01T00:00:00Z",
		"expand":        []any{"merchant"},
	}, brexTestCredentials)
	if err != nil {
		t.Fatalf("list_primary_card_transactions: %v", err)
	}
	if lastQuery.Get("user_ids") != "u1" || lastQuery.Get("posted_at_start") != "2026-01-01T00:00:00Z" {
		t.Fatalf("query = %v", lastQuery)
	}
	transaction := out.(map[string]any)["items"].([]any)[0].(map[string]any)
	if transaction["amount"] != int64(450) || transaction["merchantDescriptor"] != "COFFEE SHOP" {
		t.Fatalf("transaction = %#v", transaction)
	}

	out, err = brexExecute(executor, "brex.list_expenses", map[string]any{
		"budgetIds":        []any{"b1"},
		"status":           []any{"APPROVED"},
		"loadCustomFields": true,
	}, brexTestCredentials)
	if err != nil {
		t.Fatalf("list_expenses: %v", err)
	}
	if lastQuery.Get("budget_id[]") != "b1" || lastQuery.Get("status[]") != "APPROVED" || lastQuery.Get("load_custom_fields") != "true" {
		t.Fatalf("query = %v", lastQuery)
	}
	expense := out.(map[string]any)["items"].([]any)[0].(map[string]any)
	if expense["billingAmount"] != int64(1500) || expense["merchantDescriptor"] != "DELI" {
		t.Fatalf("expense = %#v", expense)
	}

	out, err = brexExecute(executor, "brex.get_expense", map[string]any{"id": "e1", "expand": []any{"merchant"}}, brexTestCredentials)
	if err != nil {
		t.Fatalf("get_expense: %v", err)
	}
	if lastPath != "/v1/expenses/e1" || lastQuery.Get("expand[]") != "merchant" {
		t.Fatalf("request = %s?%v", lastPath, lastQuery)
	}
	if out.(map[string]any)["expense"].(map[string]any)["id"] != "e1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = brexExecute(executor, "brex.list_budgets", map[string]any{"cursor": "c2", "limit": float64(5)}, brexTestCredentials)
	if err != nil {
		t.Fatalf("list_budgets: %v", err)
	}
	budget := out.(map[string]any)["items"].([]any)[0].(map[string]any)
	if budget["id"] != "b1" || budget["status"] != "ACTIVE" || len(budget["ownerUserIds"].([]string)) != 2 {
		t.Fatalf("budget = %#v", budget)
	}

	out, err = brexExecute(executor, "brex.get_budget", map[string]any{"id": "b1"}, brexTestCredentials)
	if err != nil {
		t.Fatalf("get_budget: %v", err)
	}
	if out.(map[string]any)["budget"].(map[string]any)["name"] != "Travel" {
		t.Fatalf("out = %#v", out)
	}
}

func TestBrexInputErrors(t *testing.T) {
	t.Parallel()
	executor := brexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"brex.get_expense", map[string]any{}},
		{"brex.get_budget", map[string]any{"id": "  "}},
		{"brex.list_users", map[string]any{"limit": "ten"}},
		{"brex.list_expenses", map[string]any{"limit": float64(1.5)}},
		{"brex.list_budgets", map[string]any{"limit": "ten"}},
	} {
		_, err := brexExecute(executor, test.action, test.input, brexTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := brexExecute(executor, "brex.unknown", map[string]any{}, brexTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBrexInvalidItems(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		action string
		body   string
	}{
		{"brex.list_users", `{"items":[null]}`},
		{"brex.list_users", `{"items":[{"first_name":"Ada"}]}`},
		{"brex.list_card_accounts", `["not-an-object"]`},
	} {
		executor := brexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, test.body)
		})
		_, err := brexExecute(executor, test.action, nil, brexTestCredentials)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestBrexUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"denied"}`, "provider_error"},
		{http.StatusForbidden, `{"type":"forbidden"}`, "provider_error"},
		{http.StatusBadRequest, `{"message":"bad"}`, "provider_error"},
		{http.StatusNotFound, `{"code":"missing"}`, "provider_error"},
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{http.StatusOK, `{"items":"not-an-array"}`, "provider_error"},
	}
	for _, test := range tests {
		executor := brexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := brexExecute(executor, "brex.list_users", map[string]any{}, brexTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestBrexCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := brexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := brexExecute(executor, "brex.get_current_user", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestBrexProxyCredentialErrors(t *testing.T) {
	t.Parallel()
	proxy := NewBrexProxy()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{
			Method:      http.MethodGet,
			Path:        "/v2/users",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
