package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const chaserhqAPIBaseURL = "https://openapi.chaserhq.com"

type chaserhqCredential struct {
	APISecret string `json:"apiSecret"`
}

// chaserhqExecutor implements the ChaserHQ organisation, customer, invoice and
// invoice history read actions plus the ChaserHQ proxy.
type chaserhqExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChaserhqExecutor() *chaserhqExecutor {
	return &chaserhqExecutor{client: http.DefaultClient, baseURL: chaserhqAPIBaseURL}
}

func (e *chaserhqExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "ChaserHQ", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	var credential chaserhqCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ChaserHQ Connection credential must be JSON with an apiKey.")
	}
	apiSecret := strings.TrimSpace(credential.APISecret)
	if apiSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ChaserHQ Connection apiSecret is required.")
	}
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"+apiSecret))

	switch req.ActionID {
	case "chaserhq.get_status":
		return e.getStatus(ctx, auth, apiKey, apiSecret)
	case "chaserhq.get_organisation":
		return e.getOrganisation(ctx, auth, apiKey, apiSecret)
	case "chaserhq.list_customers":
		return e.list(ctx, auth, apiKey, apiSecret, "customers", "/v1/customers", req.Input, chaserhqCustomerFilterFields)
	case "chaserhq.get_customer":
		return e.getCustomer(ctx, auth, apiKey, apiSecret, req.Input)
	case "chaserhq.list_invoices":
		return e.list(ctx, auth, apiKey, apiSecret, "invoices", "/v1/invoices", req.Input, chaserhqInvoiceFilterFields)
	case "chaserhq.get_invoice":
		return e.getInvoice(ctx, auth, apiKey, apiSecret, req.Input)
	case "chaserhq.list_invoice_history":
		return e.list(ctx, auth, apiKey, apiSecret, "histories", "/v1/invoices/history", req.Input, chaserhqHistoryFilterFields)
	case "chaserhq.get_invoice_history":
		return e.getInvoiceHistory(ctx, auth, apiKey, apiSecret, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *chaserhqExecutor) getStatus(ctx context.Context, auth, apiKey, apiSecret string) (any, error) {
	payload, err := e.request(ctx, auth, apiKey, apiSecret, "/status/", nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"ok": true, "raw": payload}, nil
}

func (e *chaserhqExecutor) getOrganisation(ctx context.Context, auth, apiKey, apiSecret string) (any, error) {
	payload, err := e.request(ctx, auth, apiKey, apiSecret, "/v1/organisation", nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"organisation": chaserhqDataOrPayload(payload)}, nil
}

func (e *chaserhqExecutor) list(ctx context.Context, auth, apiKey, apiSecret, key, path string, input map[string]any, fields map[string]string) (any, error) {
	query, err := chaserhqListQuery(input, fields)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, apiKey, apiSecret, path, query)
	if err != nil {
		return nil, err
	}

	return chaserhqListOutput(payload, key), nil
}

func (e *chaserhqExecutor) getCustomer(ctx context.Context, auth, apiKey, apiSecret string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "customerId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if fields := chaserhqJoinStrings(input["additionalFields"]); fields != "" {
		query.Set("additional_fields", fields)
	}
	payload, err := e.request(ctx, auth, apiKey, apiSecret, "/v1/customers/"+url.PathEscape(id), query)
	if err != nil {
		return nil, err
	}

	return map[string]any{"customer": chaserhqDataOrPayload(payload)}, nil
}

func (e *chaserhqExecutor) getInvoice(ctx context.Context, auth, apiKey, apiSecret string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "invoiceId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, apiKey, apiSecret, "/v1/invoices/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"invoice": chaserhqDataOrPayload(payload)}, nil
}

func (e *chaserhqExecutor) getInvoiceHistory(ctx context.Context, auth, apiKey, apiSecret string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "invoiceId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, apiKey, apiSecret, "/v1/invoices/"+url.PathEscape(id)+"/history", nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"history": chaserhqDataOrPayload(payload)}, nil
}

func (e *chaserhqExecutor) request(ctx context.Context, auth, apiKey, apiSecret, path string, query url.Values) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": auth},
	})
	if err != nil {
		return nil, chaserhqRedactError(err, apiKey, apiSecret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		if parseErr != nil && len(strings.TrimSpace(string(raw))) > 0 {
			payload = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderStatusError(status, chaserhqRedact(chaserhqErrorMessage(payload, status), apiKey, apiSecret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func chaserhqRedact(message, apiKey, apiSecret string) string {
	message = providers.ProviderRedactKey(message, apiSecret)

	return providers.ProviderRedactKey(message, apiKey)
}

func chaserhqRedactError(err error, apiKey, apiSecret string) error {
	err = providers.ProviderRedactError(err, apiSecret)

	return providers.ProviderRedactError(err, apiKey)
}

func chaserhqErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
		if message, ok := record["error"].(string); ok && message != "" {
			return message
		}
	}
	if text, ok := payload.(string); ok && text != "" {
		return text
	}

	return fmt.Sprintf("ChaserHQ request failed with HTTP %d", status)
}

func chaserhqDataOrPayload(payload any) any {
	if record, ok := payload.(map[string]any); ok {
		if data, ok := record["data"]; ok && data != nil {
			return data
		}
	}

	return payload
}

func chaserhqListOutput(payload any, key string) map[string]any {
	record, _ := payload.(map[string]any)
	data, _ := record["data"].([]any)
	if data == nil {
		data = []any{}
	}

	return map[string]any{
		key: data,
		"pagination": map[string]any{
			"pageNumber": chaserhqNullableNumber(record["page_number"], record["pageNumber"]),
			"pageSize":   chaserhqNullableNumber(record["page_size"], record["pageSize"]),
			"totalCount": chaserhqNullableNumber(record["total_count"], record["totalCount"]),
		},
	}
}

func chaserhqNullableNumber(values ...any) any {
	for _, value := range values {
		if number, ok := value.(float64); ok {
			return number
		}
	}

	return nil
}

func chaserhqListQuery(input map[string]any, fields map[string]string) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"limit", "page"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	if fields := chaserhqJoinStrings(input["additionalFields"]); fields != "" {
		query.Set("additional_fields", fields)
	}
	// fields is the documented ChaserHQ filter set; unknown filter keys are not
	// forwarded to the upstream API.
	filters, _ := input["filters"].(map[string]any)
	for inputName, queryName := range fields {
		filter, _ := filters[inputName].(map[string]any)
		for _, operator := range []string{"eq", "ne", "gt", "lt", "gte", "lte", "in", "nin"} {
			value := filter[operator]
			switch typed := value.(type) {
			case nil:
			case []any:
				parts := make([]string, 0, len(typed))
				for _, item := range typed {
					parts = append(parts, chaserhqQueryValue(item))
				}
				query.Set("filter["+queryName+"]["+operator+"]", strings.Join(parts, ","))
			default:
				if text := chaserhqQueryValue(typed); text != "" {
					query.Set("filter["+queryName+"]["+operator+"]", text)
				}
			}
		}
	}

	return query, nil
}

func chaserhqQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(value)
	}
}

func chaserhqJoinStrings(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, chaserhqQueryValue(item))
	}

	return strings.Join(parts, ",")
}

var chaserhqCustomerFilterFields = map[string]string{
	"externalId":          "external_id",
	"companyName":         "company_name",
	"contactFirstName":    "contact_first_name",
	"contactLastName":     "contact_last_name",
	"contactEmailAddress": "contact_email_address",
	"status":              "status",
}

var chaserhqInvoiceFilterFields = map[string]string{
	"invoiceId":          "invoice_id",
	"invoiceNumber":      "invoice_number",
	"status":             "status",
	"currencyCode":       "currency_code",
	"customerExternalId": "customer_external_id",
	"amountDue":          "amount_due",
	"amountPaid":         "amount_paid",
	"total":              "total",
	"subTotal":           "sub_total",
	"date":               "date",
	"dueDate":            "due_date",
	"fullyPaidDate":      "fully_paid_date",
}

var chaserhqHistoryFilterFields = map[string]string{
	"invoiceId":     "invoice_id",
	"invoiceNumber": "invoice_number",
	"contactId":     "contact_id",
}

type chaserhqProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewChaserhqProxy() *chaserhqProxy {
	return &chaserhqProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(encoded string) (string, string) {
				return "Authorization", "Basic " + encoded
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *chaserhqProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "ChaserHQ")
	if err != nil {
		return nil, err
	}
	var credential chaserhqCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ChaserHQ Connection credential must be JSON with an apiKey.")
	}
	apiSecret := strings.TrimSpace(credential.APISecret)
	if apiSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ChaserHQ Connection apiSecret is required.")
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": chaserhqAPIBaseURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(apiKey + ":" + apiSecret)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ChaserHQ Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
