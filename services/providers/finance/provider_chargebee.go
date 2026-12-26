package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const chargebeeSiteSuffix = ".chargebee.com"

var chargebeeSitePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

type chargebeeCredential struct {
	Site string `json:"site"`
}

// chargebeeExecutor implements the Chargebee customer, subscription, invoice and
// item price read/write actions plus the Chargebee proxy.
type chargebeeExecutor struct {
	client *http.Client
	// baseURL overrides the site-derived API base URL in tests.
	baseURL string
}

func NewChargebeeExecutor() *chargebeeExecutor {
	return &chargebeeExecutor{client: http.DefaultClient}
}

func (e *chargebeeExecutor) apiBaseURL(site string) string {
	if e.baseURL != "" {
		return strings.TrimRight(e.baseURL, "/")
	}

	return "https://" + site + chargebeeSiteSuffix + "/api/v2"
}

func (e *chargebeeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chargebee", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	var credential chargebeeCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chargebee Connection credential must be JSON with an apiKey.")
	}
	site, err := chargebeeSite(credential.Site)
	if err != nil {
		return nil, err
	}
	baseURL := e.apiBaseURL(site)

	switch req.ActionID {
	case "chargebee.list_customers":
		return e.list(ctx, baseURL, auth, secret, "/customers", "customer", "customers", req.Input)
	case "chargebee.get_customer":
		id, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		return e.get(ctx, baseURL, auth, secret, "/customers/"+url.PathEscape(id), "customer", "customer")
	case "chargebee.create_customer":
		form, err := chargebeeCustomerForm(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := chargebeeRequest(ctx, e.client, baseURL, auth, secret, "/customers", http.MethodPost, nil, form)
		if err != nil {
			return nil, err
		}
		customer, err := chargebeeUnwrap(payload, "customer")
		if err != nil {
			return nil, err
		}

		return map[string]any{"customer": customer}, nil
	case "chargebee.list_subscriptions":
		return e.list(ctx, baseURL, auth, secret, "/subscriptions", "subscription", "subscriptions", req.Input)
	case "chargebee.get_subscription":
		id, err := providers.ProviderInputString(req.Input, "subscriptionId")
		if err != nil {
			return nil, err
		}
		return e.get(ctx, baseURL, auth, secret, "/subscriptions/"+url.PathEscape(id), "subscription", "subscription")
	case "chargebee.list_invoices":
		return e.list(ctx, baseURL, auth, secret, "/invoices", "invoice", "invoices", req.Input)
	case "chargebee.get_invoice":
		id, err := providers.ProviderInputString(req.Input, "invoiceId")
		if err != nil {
			return nil, err
		}
		return e.get(ctx, baseURL, auth, secret, "/invoices/"+url.PathEscape(id), "invoice", "invoice")
	case "chargebee.list_item_prices":
		return e.list(ctx, baseURL, auth, secret, "/item_prices", "item_price", "itemPrices", req.Input)
	case "chargebee.get_item_price":
		id, err := providers.ProviderInputString(req.Input, "itemPriceId")
		if err != nil {
			return nil, err
		}
		return e.get(ctx, baseURL, auth, secret, "/item_prices/"+url.PathEscape(id), "item_price", "itemPrice")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *chargebeeExecutor) list(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret, path, wrapper, outputKey string, input map[string]any) (any, error) {
	query, err := chargebeeListQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := chargebeeRequest(ctx, e.client, baseURL, auth, secret, path, http.MethodGet, query, nil)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	list, listOK := record["list"].([]any)
	if !ok || !listOK {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Chargebee list response")
	}
	items := make([]any, 0, len(list))
	for _, item := range list {
		value, err := chargebeeUnwrap(item, wrapper)
		if err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	var nextOffset any
	if offset, ok := record["next_offset"].(string); ok {
		nextOffset = offset
	}

	return map[string]any{outputKey: items, "nextOffset": nextOffset}, nil
}

func (e *chargebeeExecutor) get(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret, path, wrapper, outputKey string) (any, error) {
	payload, err := chargebeeRequest(ctx, e.client, baseURL, auth, secret, path, http.MethodGet, nil, nil)
	if err != nil {
		return nil, err
	}
	value, err := chargebeeUnwrap(payload, wrapper)
	if err != nil {
		return nil, err
	}

	return map[string]any{outputKey: value}, nil
}

func chargebeeRequest(ctx context.Context, client *http.Client, baseURL string, auth providers.APIKeyAuth, secret, path, method string, query, form url.Values) (any, error) {
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Form:    form,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(chargebeeErrorMessage(payload, status), secret))
	}

	return payload, nil
}

func chargebeeErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
		if message, ok := record["error_msg"].(string); ok && message != "" {
			return message
		}
	}

	return fmt.Sprintf("Chargebee request failed with HTTP %d.", status)
}

func chargebeeUnwrap(payload any, key string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Chargebee %s response", key)
	}
	value, ok := record[key].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Chargebee %s response", key)
	}

	return value, nil
}

func chargebeeListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	limit, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return nil, err
	}
	if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	for inputName, queryName := range map[string]string{
		"offset":         "offset",
		"id":             "id[is]",
		"customerId":     "customer_id[is]",
		"subscriptionId": "subscription_id[is]",
		"email":          "email[is]",
		"status":         "status[is]",
		"itemId":         "item_id[is]",
		"sortBy":         "sort_by",
		"sortOrder":      "sort_order",
	} {
		if value := providers.ProviderOptionalString(input, inputName); value != "" {
			query.Set(queryName, value)
		}
	}

	return query, nil
}

func chargebeeCustomerForm(input map[string]any) (url.Values, error) {
	form := url.Values{}
	for inputName, field := range map[string]string{
		"id":             "id",
		"email":          "email",
		"firstName":      "first_name",
		"lastName":       "last_name",
		"phone":          "phone",
		"company":        "company",
		"vatNumber":      "vat_number",
		"autoCollection": "auto_collection",
	} {
		if value := providers.ProviderOptionalString(input, inputName); value != "" {
			form.Set(field, value)
		}
	}
	if days, ok, err := providers.ProviderOptionalInt(input, "netTermDays"); err != nil {
		return nil, err
	} else if ok {
		form.Set("net_term_days", strconv.Itoa(days))
	}
	if metadata, ok := input["metadata"].(map[string]any); ok {
		for key, value := range metadata {
			form.Set("meta_data["+key+"]", chargebeeStringValue(value))
		}
	}

	return form, nil
}

func chargebeeStringValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprint(value)
	}
}

func chargebeeSite(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Chargebee Connection site is required.")
	}
	candidate := trimmed
	if strings.HasPrefix(candidate, "http://") || strings.HasPrefix(candidate, "https://") {
		parsed, err := url.Parse(candidate)
		if err != nil || parsed.Hostname() == "" {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Chargebee Connection site must be a Chargebee site name or URL.")
		}
		candidate = parsed.Hostname()
	}
	if strings.HasSuffix(strings.ToLower(candidate), chargebeeSiteSuffix) {
		candidate = candidate[:len(candidate)-len(chargebeeSiteSuffix)]
	}
	normalized := strings.ToLower(candidate)
	if !chargebeeSitePattern.MatchString(normalized) {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Chargebee Connection site must be a Chargebee site name or URL.")
	}

	return normalized, nil
}

type chargebeeProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewChargebeeProxy() *chargebeeProxy {
	return &chargebeeProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"))
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *chargebeeProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Chargebee")
	if err != nil {
		return nil, err
	}
	var credential chargebeeCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chargebee Connection credential must be JSON with an apiKey.")
	}
	site, err := chargebeeSite(credential.Site)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": "https://" + site + chargebeeSiteSuffix + "/api/v2",
		"apiKey":  apiKey,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chargebee Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
