package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

// chartMogulBaseURL is the ChartMogul REST API root.
const chartMogulBaseURL = "https://api.chartmogul.com"

// chartMogulExecutor implements the read-only ChartMogul API actions.
type chartMogulExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChartMogulExecutor() *chartMogulExecutor {
	return &chartMogulExecutor{client: http.DefaultClient, baseURL: chartMogulBaseURL}
}

func (e *chartMogulExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "ChartMogul", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "chartmogul.get_account":
		return e.getAccount(ctx, auth, req.Input)
	case "chartmogul.list_sources":
		return e.listSources(ctx, auth, req.Input)
	case "chartmogul.list_customers":
		return e.listCustomers(ctx, auth, req.Input)
	case "chartmogul.get_customer":
		return e.getCustomer(ctx, auth, req.Input)
	case "chartmogul.list_contacts":
		return e.listContacts(ctx, auth, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *chartMogulExecutor) getAccount(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	include, err := chartMogulInclude(input)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if include != "" {
		query.Set("include", include)
	}

	record, err := e.get(ctx, auth, "/v1/account", query, false)
	if err != nil {
		return nil, err
	}

	return map[string]any{"account": chartMogulAccount(record)}, nil
}

func (e *chartMogulExecutor) listSources(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	query := url.Values{}
	if value := providers.ProviderOptionalString(input, "name"); value != "" {
		query.Set("name", value)
	}
	if value := providers.ProviderOptionalString(input, "system"); value != "" {
		query.Set("system", value)
	}

	record, err := e.get(ctx, auth, "/v1/data_sources", query, false)
	if err != nil {
		return nil, err
	}

	sources := make([]any, 0)
	for _, item := range chartMogulArray(record, "data_sources") {
		source, _ := item.(map[string]any)
		sources = append(sources, chartMogulDataSource(source))
	}

	return map[string]any{"dataSources": sources}, nil
}

func (e *chartMogulExecutor) listCustomers(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	perPage, hasPerPage, err := chartMogulPerPage(input)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, param := range map[string]string{
		"dataSourceUuid": "data_source_uuid",
		"externalId":     "external_id",
		"email":          "email",
		"status":         "status",
		"system":         "system",
		"cursor":         "cursor",
	} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(param, value)
		}
	}
	if value, ok := input["withAssociatedEmails"].(bool); ok {
		query.Set("with_associated_emails", strconv.FormatBool(value))
	}
	if hasPerPage {
		query.Set("per_page", strconv.Itoa(perPage))
	}

	record, err := e.get(ctx, auth, "/v1/customers", query, false)
	if err != nil {
		return nil, err
	}

	customers := make([]any, 0)
	for _, item := range chartMogulArray(record, "entries") {
		customer, _ := item.(map[string]any)
		customers = append(customers, chartMogulCustomer(customer))
	}

	return map[string]any{
		"customers": customers,
		"cursor":    chartMogulNullableString(record["cursor"]),
		"hasMore":   record["has_more"] == true,
	}, nil
}

func (e *chartMogulExecutor) getCustomer(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	customerUUID, err := providers.ProviderInputString(input, "customerUuid")
	if err != nil {
		return nil, err
	}

	record, err := e.get(ctx, auth, "/v1/customers/"+url.PathEscape(customerUUID), nil, true)
	if err != nil {
		return nil, err
	}

	return map[string]any{"customer": chartMogulCustomer(record)}, nil
}

func (e *chartMogulExecutor) listContacts(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	perPage, hasPerPage, err := chartMogulPerPage(input)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, param := range map[string]string{
		"email":              "email",
		"customerExternalId": "customer_external_id",
		"customerUuid":       "customer_uuid",
		"dataSourceUuid":     "data_source_uuid",
		"cursor":             "cursor",
	} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(param, value)
		}
	}
	if hasPerPage {
		query.Set("per_page", strconv.Itoa(perPage))
	}

	record, err := e.get(ctx, auth, "/v1/contacts", query, false)
	if err != nil {
		return nil, err
	}

	contacts := make([]any, 0)
	for _, item := range chartMogulArray(record, "entries") {
		contact, _ := item.(map[string]any)
		contacts = append(contacts, chartMogulContact(contact))
	}

	return map[string]any{
		"contacts": contacts,
		"cursor":   chartMogulNullableString(record["cursor"]),
		"hasMore":  record["has_more"] == true,
	}, nil
}

// get performs one authenticated ChartMogul GET and returns the decoded JSON
// object. notFoundAsInvalidInput maps a 404 onto invalid_input, which is how
// get_customer reports an unknown customer UUID.
func (e *chartMogulExecutor) get(
	ctx context.Context,
	auth providers.APIKeyAuth,
	path string,
	query url.Values,
	notFoundAsInvalidInput bool,
) (map[string]any, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := chartMogulErrorMessage(raw)
		if status == http.StatusNotFound && notFoundAsInvalidInput {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return providers.ProviderJSONObject(raw, "ChartMogul")
}

// ChartMogulIdentitySpec declares ChartMogul's identity query; IdentityRunner
// owns the auth, call, classify, parse, extract and redact flow.
var ChartMogulIdentitySpec = credentials.IdentitySpec{
	Label:           "ChartMogul",
	Path:            "/v1/account",
	Injection:       providers.APIKeyBasic(":"),
	ErrorMessage:    chartMogulErrorMessage,
	IdentityFields:  []string{"chartmogul_account_uuid", "email"},
	InvalidResponse: "ChartMogul returned a non-object JSON response.",
	MissingIdentity: "ChartMogul returned an account without an id.",
}

// QueryIdentity resolves the ChartMogul account of an API key. A key
// ChartMogul rejects is contract.ErrCredentialInvalid; anything else stays transient.
func (e *chartMogulExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	return providers.NewIdentityRunner(e.client, e.baseURL, ChartMogulIdentitySpec).QueryIdentity(ctx, credential)
}

func chartMogulInclude(input map[string]any) (string, error) {
	value, ok := input["include"]
	if !ok || value == nil {
		return "", nil
	}

	var items []string
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return "", contract.Errorf(contract.ErrInvalidInput, "include must be a non-empty array of strings.")
			}
			items = append(items, text)
		}
	case []string:
		items = typed
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "include must be a non-empty array of strings.")
	}
	if len(items) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "include must be a non-empty array of strings.")
	}

	return strings.Join(items, ","), nil
}

func chartMogulPerPage(input map[string]any) (int, bool, error) {
	value, present, err := providers.ProviderOptionalInt(input, "perPage")
	if err != nil {
		return 0, false, err
	}
	if present && (value < 1 || value > 200) {
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 200.")
	}

	return value, present, nil
}

func chartMogulErrorMessage(raw []byte) string {
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if text := strings.TrimSpace(string(raw)); text != "" {
			return text
		}

		return "ChartMogul request failed."
	}

	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"message", "error", "error_message"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	for _, key := range []string{"error", "errors"} {
		if nested, ok := record[key].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if items, ok := record["errors"].([]any); ok {
		var messages []string
		for _, item := range items {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				messages = append(messages, text)
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, ", ")
		}
	}

	return "ChartMogul request failed."
}

func chartMogulAccount(record map[string]any) map[string]any {
	return map[string]any{
		"uuid":        chartMogulNullableString(record["chartmogul_account_uuid"]),
		"name":        chartMogulNullableString(record["name"]),
		"currency":    chartMogulNullableString(record["currency"]),
		"timeZone":    chartMogulNullableString(record["time_zone"]),
		"weekStartOn": chartMogulNullableString(record["week_start_on"]),
		"raw":         record,
	}
}

func chartMogulDataSource(record map[string]any) map[string]any {
	return map[string]any{
		"uuid":      chartMogulNullableString(record["uuid"]),
		"name":      chartMogulNullableString(record["name"]),
		"system":    chartMogulNullableString(record["system"]),
		"createdAt": chartMogulNullableString(record["created_at"]),
		"status":    chartMogulNullableString(record["status"]),
		"raw":       record,
	}
}

func chartMogulCustomer(record map[string]any) map[string]any {
	return map[string]any{
		"uuid":             chartMogulNullableString(record["uuid"]),
		"externalId":       chartMogulNullableString(record["external_id"]),
		"externalIds":      chartMogulStringArray(record["external_ids"]),
		"dataSourceUuid":   chartMogulNullableString(record["data_source_uuid"]),
		"dataSourceUuids":  chartMogulStringArray(record["data_source_uuids"]),
		"name":             chartMogulNullableString(record["name"]),
		"email":            chartMogulNullableString(record["email"]),
		"status":           chartMogulNullableString(record["status"]),
		"company":          chartMogulNullableString(record["company"]),
		"country":          chartMogulNullableString(record["country"]),
		"state":            chartMogulNullableString(record["state"]),
		"city":             chartMogulNullableString(record["city"]),
		"customerSince":    chartMogulNullableString(firstPresent(record, "customer-since", "customer_since")),
		"mrr":              chartMogulNullableNumber(record["mrr"]),
		"arr":              chartMogulNullableNumber(record["arr"]),
		"currency":         chartMogulNullableString(record["currency"]),
		"chartmogulUrl":    chartMogulNullableString(firstPresent(record, "chartmogul-url", "chartmogul_url")),
		"billingSystemUrl": chartMogulNullableString(firstPresent(record, "billing-system-url", "billing_system_url")),
		"raw":              record,
	}
}

func chartMogulContact(record map[string]any) map[string]any {
	return map[string]any{
		"uuid":               chartMogulNullableString(record["uuid"]),
		"customerUuid":       chartMogulNullableString(record["customer_uuid"]),
		"customerExternalId": chartMogulNullableString(record["customer_external_id"]),
		"dataSourceUuid":     chartMogulNullableString(record["data_source_uuid"]),
		"externalId":         chartMogulNullableString(record["external_id"]),
		"firstName":          chartMogulNullableString(record["first_name"]),
		"lastName":           chartMogulNullableString(record["last_name"]),
		"title":              chartMogulNullableString(record["title"]),
		"email":              chartMogulNullableString(record["email"]),
		"phone":              chartMogulNullableString(record["phone"]),
		"linkedIn":           chartMogulNullableString(record["linked_in"]),
		"twitter":            chartMogulNullableString(record["twitter"]),
		"position":           chartMogulNullableInteger(record["position"]),
		"raw":                record,
	}
}

func chartMogulArray(record map[string]any, key string) []any {
	items, _ := record[key].([]any)

	return items
}

func chartMogulNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func chartMogulNullableNumber(value any) any {
	if number, ok := value.(float64); ok {
		return number
	}

	return nil
}

func chartMogulNullableInteger(value any) any {
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return int(number)
	}

	return nil
}

func chartMogulStringArray(value any) []string {
	items, _ := value.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func firstPresent(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok {
			return value
		}
	}

	return nil
}
