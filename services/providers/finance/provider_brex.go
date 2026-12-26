package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const brexBaseURL = "https://api.brex.com"

// brexExecutor implements the Brex user, company, card, transaction, expense
// and budget read actions.
type brexExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBrexExecutor() *brexExecutor {
	return &brexExecutor{client: http.DefaultClient, baseURL: brexBaseURL}
}

func (e *brexExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Brex", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "brex.get_current_user":
		payload, err := e.get(ctx, auth, secret, "/v2/users/me", nil)
		if err != nil {
			return nil, err
		}
		user, err := brexNormalizeRecord(payload, brexUser, "user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user, "raw": payload}, nil
	case "brex.get_company":
		payload, err := e.get(ctx, auth, secret, "/v2/company", nil)
		if err != nil {
			return nil, err
		}
		company, err := brexNormalizeRecord(payload, brexCompany, "company")
		if err != nil {
			return nil, err
		}
		return map[string]any{"company": company, "raw": payload}, nil
	case "brex.list_users":
		query := url.Values{}
		brexSetString(query, "cursor", req.Input, "cursor")
		if err := brexSetInt(query, "limit", req.Input, "limit"); err != nil {
			return nil, err
		}
		brexSetString(query, "email", req.Input, "email")
		brexSetString(query, "remote_display_id", req.Input, "remoteDisplayId")
		brexAppendArray(query, "expand[]", req.Input, "expand")
		payload, err := e.get(ctx, auth, secret, "/v2/users", query)
		if err != nil {
			return nil, err
		}
		return brexPage(payload, "users", brexUser)
	case "brex.list_card_accounts":
		payload, err := e.get(ctx, auth, secret, "/v2/accounts/card", nil)
		if err != nil {
			return nil, err
		}
		if items, ok := payload.([]any); ok {
			normalized, err := brexMapItems(items, brexCardAccount, "card accounts")
			if err != nil {
				return nil, err
			}
			return map[string]any{"items": normalized, "nextCursor": nil, "raw": payload}, nil
		}
		return brexPage(payload, "card accounts", brexCardAccount)
	case "brex.list_primary_card_transactions":
		query := url.Values{}
		brexSetString(query, "cursor", req.Input, "cursor")
		if err := brexSetInt(query, "limit", req.Input, "limit"); err != nil {
			return nil, err
		}
		brexAppendArray(query, "user_ids", req.Input, "userIds")
		brexSetString(query, "posted_at_start", req.Input, "postedAtStart")
		brexAppendArray(query, "expand[]", req.Input, "expand")
		payload, err := e.get(ctx, auth, secret, "/v2/transactions/card/primary", query)
		if err != nil {
			return nil, err
		}
		return brexPage(payload, "transactions", brexTransaction)
	case "brex.list_expenses":
		query := url.Values{}
		brexSetString(query, "cursor", req.Input, "cursor")
		if err := brexSetInt(query, "limit", req.Input, "limit"); err != nil {
			return nil, err
		}
		brexAppendArray(query, "expand[]", req.Input, "expand")
		brexAppendArray(query, "user_id[]", req.Input, "userIds")
		brexAppendArray(query, "parent_expense_id[]", req.Input, "parentExpenseIds")
		brexAppendArray(query, "budget_id[]", req.Input, "budgetIds")
		brexAppendArray(query, "spending_entity_id[]", req.Input, "spendingEntityIds")
		brexAppendArray(query, "expense_type[]", req.Input, "expenseType")
		brexAppendArray(query, "status[]", req.Input, "status")
		brexAppendArray(query, "payment_status[]", req.Input, "paymentStatus")
		brexSetString(query, "purchased_at_start", req.Input, "purchasedAtStart")
		brexSetString(query, "purchased_at_end", req.Input, "purchasedAtEnd")
		brexSetString(query, "updated_at_start", req.Input, "updatedAtStart")
		brexSetString(query, "updated_at_end", req.Input, "updatedAtEnd")
		brexSetString(query, "payment_posted_at_start", req.Input, "paymentPostedAtStart")
		brexSetString(query, "payment_posted_at_end", req.Input, "paymentPostedAtEnd")
		brexSetBool(query, "load_custom_fields", req.Input, "loadCustomFields")
		payload, err := e.get(ctx, auth, secret, "/v1/expenses", query)
		if err != nil {
			return nil, err
		}
		return brexPage(payload, "expenses", brexExpense)
	case "brex.get_expense":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		brexAppendArray(query, "expand[]", req.Input, "expand")
		brexSetBool(query, "load_custom_fields", req.Input, "loadCustomFields")
		payload, err := e.get(ctx, auth, secret, "/v1/expenses/"+url.PathEscape(id), query)
		if err != nil {
			return nil, err
		}
		expense, err := brexNormalizeRecord(payload, brexExpense, "expense")
		if err != nil {
			return nil, err
		}
		return map[string]any{"expense": expense, "raw": payload}, nil
	case "brex.list_budgets":
		query := url.Values{}
		brexSetString(query, "cursor", req.Input, "cursor")
		if err := brexSetInt(query, "limit", req.Input, "limit"); err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, auth, secret, "/v2/budgets", query)
		if err != nil {
			return nil, err
		}
		return brexPage(payload, "budgets", brexBudget)
	case "brex.get_budget":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, auth, secret, "/v2/budgets/"+url.PathEscape(id), nil)
		if err != nil {
			return nil, err
		}
		budget, err := brexNormalizeRecord(payload, brexBudget, "budget")
		if err != nil {
			return nil, err
		}
		return map[string]any{"budget": budget, "raw": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *brexExecutor) get(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := brexDecode(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(brexErrorMessage(payload, raw, status), secret))
	}

	return payload, nil
}

func brexDecode(raw []byte) any {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return strings.TrimSpace(string(raw))
	}

	return payload
}

func brexErrorMessage(payload any, raw []byte, status int) string {
	switch value := payload.(type) {
	case string:
		if text := strings.TrimSpace(value); text != "" {
			return text
		}
	case map[string]any:
		for _, field := range []string{"message", "type", "code"} {
			if text, ok := value[field].(string); ok && text != "" {
				return text
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" && payload == nil {
		return text
	}

	return fmt.Sprintf("Brex API request failed with %d", status)
}

func brexSetString(query url.Values, name string, input map[string]any, field string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		query.Set(name, value)
	}
}

func brexSetInt(query url.Values, name string, input map[string]any, field string) error {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func brexSetBool(query url.Values, name string, input map[string]any, field string) {
	if value, ok := input[field].(bool); ok {
		query.Set(name, strconv.FormatBool(value))
	}
}

func brexAppendArray(query url.Values, name string, input map[string]any, field string) {
	items, ok := input[field].([]any)
	if !ok {
		return
	}
	for _, item := range items {
		switch value := item.(type) {
		case string:
			query.Add(name, value)
		default:
			query.Add(name, fmt.Sprint(value))
		}
	}
}

func brexPage(payload any, name string, normalize func(any) map[string]any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Brex %s response", name)
	}
	items, ok := record["items"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Brex %s response", name)
	}
	normalized, err := brexMapItems(items, normalize, name)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"items":      normalized,
		"nextCursor": brexNullableString(record, "next_cursor"),
		"raw":        payload,
	}, nil
}

func brexMapItems(items []any, normalize func(any) map[string]any, name string) ([]any, error) {
	out := make([]any, 0, len(items))
	for _, item := range items {
		normalized, err := brexNormalizeRecord(item, normalize, name)
		if err != nil {
			return nil, err
		}
		out = append(out, normalized)
	}

	return out, nil
}

func brexNormalizeRecord(value any, normalize func(any) map[string]any, name string) (map[string]any, error) {
	record := brexRecord(value)
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Brex %s response", name)
	}
	normalized := normalize(record)
	if id, ok := normalized["id"].(string); !ok || id == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Brex %s response", name)
	}

	return normalized, nil
}

func brexRecord(value any) map[string]any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func brexString(record map[string]any, field string) string {
	text, _ := record[field].(string)

	return text
}

func brexNullableString(record map[string]any, field string) any {
	if record == nil || record[field] == nil {
		return nil
	}
	if text, ok := record[field].(string); ok {
		return text
	}

	return fmt.Sprint(record[field])
}

func brexInteger(record map[string]any, field string) any {
	number, ok := record[field].(float64)
	if !ok || number != math.Trunc(number) {
		return nil
	}

	return int64(number)
}

func brexStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func brexCompact(value map[string]any) map[string]any {
	out := make(map[string]any, len(value))
	for name, child := range value {
		if child != nil {
			out[name] = child
		}
	}

	return out
}

func brexUser(value any) map[string]any {
	record := brexRecord(value)
	return brexCompact(map[string]any{
		"id":              brexString(record, "id"),
		"firstName":       brexString(record, "first_name"),
		"lastName":        brexString(record, "last_name"),
		"email":           brexString(record, "email"),
		"status":          brexNullableString(record, "status"),
		"managerId":       brexNullableString(record, "manager_id"),
		"departmentId":    brexNullableString(record, "department_id"),
		"locationId":      brexNullableString(record, "location_id"),
		"titleId":         brexNullableString(record, "title_id"),
		"remoteDisplayId": brexNullableString(record, "remote_display_id"),
		"raw":             brexRecordOrEmpty(record),
	})
}

func brexCompany(value any) map[string]any {
	record := brexRecord(value)
	return brexCompact(map[string]any{
		"id":          brexString(record, "id"),
		"legalName":   brexString(record, "legal_name"),
		"accountType": brexString(record, "account_type"),
		"raw":         brexRecordOrEmpty(record),
	})
}

func brexCardAccount(value any) map[string]any {
	record := brexRecord(value)
	currentBalance := brexRecord(record["current_balance"])
	availableBalance := brexRecord(record["available_balance"])
	accountLimit := brexRecord(record["account_limit"])
	statementPeriod := brexRecord(record["current_statement_period"])
	return brexCompact(map[string]any{
		"id":                       brexString(record, "id"),
		"status":                   brexNullableString(record, "status"),
		"currentBalanceAmount":     brexInteger(currentBalance, "amount"),
		"currentBalanceCurrency":   brexNullableString(currentBalance, "currency"),
		"availableBalanceAmount":   brexInteger(availableBalance, "amount"),
		"availableBalanceCurrency": brexNullableString(availableBalance, "currency"),
		"accountLimitAmount":       brexInteger(accountLimit, "amount"),
		"accountLimitCurrency":     brexNullableString(accountLimit, "currency"),
		"statementStartDate":       brexNullableString(statementPeriod, "start_date"),
		"statementEndDate":         brexNullableString(statementPeriod, "end_date"),
		"raw":                      brexRecordOrEmpty(record),
	})
}

func brexTransaction(value any) map[string]any {
	record := brexRecord(value)
	amount := brexRecord(record["amount"])
	merchant := brexRecord(record["merchant"])
	return brexCompact(map[string]any{
		"id":                 brexString(record, "id"),
		"description":        brexString(record, "description"),
		"amount":             brexInteger(amount, "amount"),
		"currency":           brexNullableString(amount, "currency"),
		"initiatedAtDate":    brexString(record, "initiated_at_date"),
		"postedAtDate":       brexString(record, "posted_at_date"),
		"type":               brexNullableString(record, "type"),
		"cardId":             brexNullableString(record, "card_id"),
		"expenseId":          brexNullableString(record, "expense_id"),
		"merchantDescriptor": brexNullableString(merchant, "raw_descriptor"),
		"raw":                brexRecordOrEmpty(record),
	})
}

func brexExpense(value any) map[string]any {
	record := brexRecord(value)
	billingAmount := brexRecord(record["billing_amount"])
	originalAmount := brexRecord(record["original_amount"])
	purchasedAmount := brexRecord(record["purchased_amount"])
	merchant := brexRecord(record["merchant"])
	return brexCompact(map[string]any{
		"id":                 brexString(record, "id"),
		"memo":               brexNullableString(record, "memo"),
		"status":             brexNullableString(record, "status"),
		"paymentStatus":      brexNullableString(record, "payment_status"),
		"category":           brexNullableString(record, "category"),
		"userId":             brexNullableString(record, "user_id"),
		"budgetId":           brexNullableString(record, "budget_id"),
		"merchantDescriptor": brexNullableString(merchant, "raw_descriptor"),
		"purchasedAt":        brexNullableString(record, "purchased_at"),
		"updatedAt":          brexNullableString(record, "updated_at"),
		"billingAmount":      brexInteger(billingAmount, "amount"),
		"billingCurrency":    brexNullableString(billingAmount, "currency"),
		"originalAmount":     brexInteger(originalAmount, "amount"),
		"originalCurrency":   brexNullableString(originalAmount, "currency"),
		"purchasedAmount":    brexInteger(purchasedAmount, "amount"),
		"purchasedCurrency":  brexNullableString(purchasedAmount, "currency"),
		"raw":                brexRecordOrEmpty(record),
	})
}

func brexBudget(value any) map[string]any {
	record := brexRecord(value)
	amount := brexRecord(record["amount"])
	return brexCompact(map[string]any{
		"id":                   brexString(record, "budget_id"),
		"accountId":            brexString(record, "account_id"),
		"name":                 brexString(record, "name"),
		"description":          brexNullableString(record, "description"),
		"parentBudgetId":       brexNullableString(record, "parent_budget_id"),
		"ownerUserIds":         brexStringArray(record["owner_user_ids"]),
		"periodRecurrenceType": brexString(record, "period_recurrence_type"),
		"startDate":            brexNullableString(record, "start_date"),
		"endDate":              brexNullableString(record, "end_date"),
		"amount":               brexInteger(amount, "amount"),
		"currency":             brexNullableString(amount, "currency"),
		"status":               brexString(record, "spend_budget_status"),
		"limitType":            brexNullableString(record, "limit_type"),
		"raw":                  brexRecordOrEmpty(record),
	})
}

func brexRecordOrEmpty(record map[string]any) map[string]any {
	if record == nil {
		return map[string]any{}
	}

	return record
}

// brexProxy forwards caller requests to the Brex API with the Connection's
// Bearer token, reusing the bounded generic proxy.
type brexProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewBrexProxy() *brexProxy {
	return &brexProxy{
		baseURL: brexBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Bearer " + apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *brexProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Brex")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Brex Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
