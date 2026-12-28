package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const xeroAPIBaseURL = "https://api.xero.com/api.xro/2.0"

type XeroRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var xeroRequiredFields = map[string][]string{
	"xero.create_contact":           []string{"name"},
	"xero.create_invoice":           []string{"contact_id", "line_items"},
	"xero.get_account":              []string{"account_id"},
	"xero.get_balance_sheet":        nil,
	"xero.get_bank_transaction":     []string{"bank_transaction_id"},
	"xero.get_contact":              []string{"contact_id"},
	"xero.get_invoice":              []string{"invoice_id"},
	"xero.get_organisation":         nil,
	"xero.get_profit_and_loss":      nil,
	"xero.list_accounts":            nil,
	"xero.list_organisations":       nil,
	"xero.search_bank_transactions": nil,
	"xero.search_contacts":          nil,
	"xero.search_invoices":          nil,
	"xero.update_invoice_status":    []string{"invoice_id", "status"},
}

var xeroRoutes = map[string]XeroRoute{
	"xero.create_contact": {
		Method: "POST",
		Path:   "/Contacts",
		BodyMap: map[string]string{
			"EmailAddress": "email_address",
			"FirstName":    "first_name",
			"LastName":     "last_name",
			"Name":         "name",
		},
	},
	"xero.create_invoice": {
		Method: "POST",
		Path:   "/Invoices",
		BodyMap: map[string]string{
			"Contact":   "contact",
			"Date":      "date",
			"DueDate":   "due_date",
			"LineItems": "line_items",
			"Reference": "reference",
			"Status":    "status",
			"Type":      "type",
		},
		FixedBody: map[string]any{"Status": "DRAFT", "Type": "ACCREC"},
	},
	"xero.get_account": {
		Method: "GET",
		Path:   "/Accounts/{account_id}",
		PathMap: map[string]string{
			"{account_id}": "account_id",
		},
		ExtraRequired: []string{"account_id"},
	},
	"xero.get_balance_sheet": {
		Method: "GET",
		Path:   "/Reports/BalanceSheet",
		Query:  []string{"date"},
	},
	"xero.get_bank_transaction": {
		Method: "GET",
		Path:   "/BankTransactions/{bank_transaction_id}",
		PathMap: map[string]string{
			"{bank_transaction_id}": "bank_transaction_id",
		},
		ExtraRequired: []string{"bank_transaction_id"},
	},
	"xero.get_contact": {
		Method: "GET",
		Path:   "/Contacts/{contact_id}",
		PathMap: map[string]string{
			"{contact_id}": "contact_id",
		},
		ExtraRequired: []string{"contact_id"},
	},
	"xero.get_invoice": {
		Method: "GET",
		Path:   "/Invoices/{invoice_id}",
		PathMap: map[string]string{
			"{invoice_id}": "invoice_id",
		},
		ExtraRequired: []string{"invoice_id"},
	},
	"xero.get_organisation": {
		Method: "GET",
		Path:   "/Organisation",
	},
	"xero.get_profit_and_loss": {
		Method: "GET",
		Path:   "/Reports/ProfitAndLoss",
		Query:  []string{"fromDate", "toDate"},
	},
	"xero.list_accounts": {
		Method: "GET",
		Path:   "/Accounts",
		Query:  []string{"where"},
	},
	"xero.list_organisations": {
		Method: "GET",
		Path:   "/Organisation",
	},
	"xero.search_bank_transactions": {
		Method: "GET",
		Path:   "/BankTransactions",
		Query:  []string{"where", "page"},
	},
	"xero.search_contacts": {
		Method: "GET",
		Path:   "/Contacts",
		QueryMap: map[string]string{
			"SearchTerm": "search",
			"page":       "page",
		},
		FixedQuery: map[string]string{
			"page": "1",
		},
	},
	"xero.search_invoices": {
		Method: "GET",
		Path:   "/Invoices",
		QueryMap: map[string]string{
			"Statuses": "status",
			"page":     "page",
		},
	},
	"xero.update_invoice_status": {
		Method: "POST",
		Path:   "/Invoices/{invoice_id}",
		PathMap: map[string]string{
			"{invoice_id}": "invoice_id",
		},
		Body:          []string{"status"},
		FixedBody:     map[string]any{"InvoiceID": "REPLACE"},
		ExtraRequired: []string{"invoice_id", "status"},
	},
}

type XeroExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewXeroExecutor() *XeroExecutor {
	return &XeroExecutor{client: http.DefaultClient, baseURL: xeroAPIBaseURL, tokenURL: "https://identity.xero.com/connect/token"}
}

func (e *XeroExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := xeroRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Xero")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://identity.xero.com/connect/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Xero", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "basic",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range xeroRequiredFields[req.ActionID] {
		if err := xeroRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := xeroRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := xeroPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := xeroPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token, "xero-api-package": "xero"}
	if tenant := xeroTenantID(ctx, e.client, token, credential, input); tenant != "" {
		headers["xero-tenant-id"] = tenant
	}

	body, err := xeroBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if req.ActionID == "xero.create_invoice" {
		record, ok := body.(map[string]any)
		if ok && record["Contact"] == nil {
			contactID, err := providers.ProviderInputString(input, "contact_id")
			if err != nil {
				return nil, err
			}
			record["Contact"] = map[string]any{"ContactID": contactID}
		}
	}
	if req.ActionID == "xero.update_invoice_status" {
		if record, ok := body.(map[string]any); ok {
			record["InvoiceID"] = input["invoice_id"]
		}
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Xero"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Xero"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Xero"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func xeroBuildBody(input map[string]any, route XeroRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func xeroRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func xeroPathValue(input map[string]any, name string) (string, error) {
	if err := xeroRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func xeroTenantID(ctx context.Context, client *http.Client, token string, credential providers.OAuth2Credential, input map[string]any) string {
	if explicit := strings.TrimSpace(providers.ProviderOptionalString(input, "tenant_id")); explicit != "" {
		return explicit
	}
	for _, key := range []string{"tenant_id", "tenantId"} {
		if value, ok := credential.Extra[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     "https://api.xero.com/connections",
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + token},
	})
	if err != nil || status < 200 || status >= 300 {
		return ""
	}
	var connections []map[string]any
	if err := json.Unmarshal(raw, &connections); err != nil {
		return ""
	}
	for _, connection := range connections {
		if tenant, ok := connection["tenantId"].(string); ok && strings.TrimSpace(tenant) != "" {
			return strings.TrimSpace(tenant)
		}
	}
	return ""
}
