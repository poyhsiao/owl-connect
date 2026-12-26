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

const quadernoAuthorizationBaseURL = "https://quadernoapp.com/api"

type quadernoExecutor struct {
	client      *http.Client
	authBaseURL string
	baseURL     string
}

func NewQuadernoExecutor() *quadernoExecutor {
	return &quadernoExecutor{client: http.DefaultClient, authBaseURL: quadernoAuthorizationBaseURL}
}

type quadernoCredential struct {
	APIKey     string `json:"apiKey"`
	AccountURL string `json:"accountUrl"`
}

type quadernoRoute struct {
	method    string
	path      string
	pathID    bool
	query     []string
	bodyKey   string
	delete    bool
	list      bool
	listKey   string
	normalize func(map[string]any) map[string]any
}

var quadernoRoutes = map[string]quadernoRoute{
	"quaderno.list_contacts":      {path: "/contacts", query: []string{"page", "per_page", "q", "kind", "email"}, list: true, listKey: "contacts", normalize: quadernoNormalizeContact},
	"quaderno.get_contact":        {path: "/contacts/", pathID: true, normalize: quadernoNormalizeContact},
	"quaderno.create_contact":     {method: http.MethodPost, path: "/contacts", bodyKey: "contact", normalize: quadernoNormalizeContact},
	"quaderno.update_contact":     {method: http.MethodPut, path: "/contacts/", pathID: true, bodyKey: "contact", normalize: quadernoNormalizeContact},
	"quaderno.delete_contact":     {method: http.MethodDelete, path: "/contacts/", pathID: true, delete: true},
	"quaderno.list_products":      {path: "/items", query: []string{"page", "per_page", "q", "code"}, list: true, listKey: "products", normalize: quadernoNormalizeProduct},
	"quaderno.get_product":        {path: "/items/", pathID: true, normalize: quadernoNormalizeProduct},
	"quaderno.create_product":     {method: http.MethodPost, path: "/items", bodyKey: "product", normalize: quadernoNormalizeProduct},
	"quaderno.update_product":     {method: http.MethodPut, path: "/items/", pathID: true, bodyKey: "product", normalize: quadernoNormalizeProduct},
	"quaderno.delete_product":     {method: http.MethodDelete, path: "/items/", pathID: true, delete: true},
	"quaderno.calculate_tax_rate": {path: "/tax_rates/calculate", query: []string{"country", "region", "postal_code", "city", "amount", "currency", "tax_id", "kind"}, normalize: quadernoNormalizeTaxRate},
}

func (e *quadernoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential quadernoCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Quaderno Connection credential needs an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":x"))
	headers := map[string]string{"Authorization": authorization, "accept": "application/json"}
	if req.ActionID == "quaderno.get_account" {
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodGet, URL: e.authBaseURL + "/authorization", Headers: headers,
		})
		if err != nil {
			return nil, providers.ProviderRedactAll(err, apiKey)
		}
		payload, _ := providers.ProviderJSONValue(raw)
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(quadernoStatusError(status, payload), apiKey)
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Quaderno returned an invalid authorization response.")
		}
		identity, ok := record["identity"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Quaderno authorization response omitted identity.")
		}
		href := providers.ProviderOptionalString(identity, "href")
		if href == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Quaderno authorization identity omitted href.")
		}
		baseURL, err := quadernoNormalizeBaseURL(href)
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		subdomain, err := quadernoSubdomain(baseURL)
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		return map[string]any{
			"account": map[string]any{
				"id":               providers.ProviderNullableString(identity["id"]),
				"name":             providers.ProviderNullableString(identity["name"]),
				"email":            providers.ProviderNullableString(identity["email"]),
				"publishableKey":   providers.ProviderNullableString(identity["publishable_key"]),
				"accountUrl":       baseURL,
				"accountSubdomain": subdomain,
				"raw":              identity,
			},
		}, nil
	}

	route, ok := quadernoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	base := e.baseURL
	if base == "" {
		accountURL := strings.TrimSpace(credential.AccountURL)
		if accountURL == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Quaderno Connection credential needs an accountUrl.")
		}
		var err error
		base, err = quadernoNormalizeBaseURL(accountURL)
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.pathID {
		id, err := quadernoID(input["id"])
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	for _, key := range route.query {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: route.method, URL: target, Headers: headers}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.bodyKey != "" {
		body, ok := input[route.bodyKey].(map[string]any)
		if !ok || len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.bodyKey)
		}
		call.Body = body
		call.Headers["content-type"] = "application/json"
	}
	var responseHeader http.Header
	call.ResponseHeader = &responseHeader
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(quadernoStatusError(status, payload), apiKey)
	}
	if route.delete {
		return map[string]any{"deleted": true}, nil
	}
	if route.list {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Quaderno returned a non-array list response.")
		}
		normalized := make([]map[string]any, 0, len(items))
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Quaderno returned an invalid list item.")
			}
			normalized = append(normalized, route.normalize(object))
		}
		return map[string]any{route.listKey: normalized, "pagination": quadernoPagination(responseHeader)}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Quaderno returned an invalid response object.")
	}
	key := "item"
	if route.normalize != nil {
		switch {
		case strings.Contains(route.path, "tax_rates"):
			key = "taxRate"
		case strings.Contains(route.path, "items"):
			key = "product"
		default:
			key = "contact"
		}
		return map[string]any{key: route.normalize(object)}, nil
	}
	return map[string]any{key: object}, nil
}

func quadernoID(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return strings.TrimSpace(typed), nil
		}
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(typed), nil
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "id is required.")
}

func quadernoNormalizeBaseURL(value string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (!strings.HasSuffix(parsed.Path, "/api/") && !strings.HasSuffix(parsed.Path, "/api")) {
		return "", contract.Errorf(contract.ErrProviderRequest, "Quaderno accountUrl is not a valid API URL.")
	}
	parsed.Path = "/api"
	parsed.RawQuery, parsed.Fragment = "", ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func quadernoSubdomain(baseURL string) (string, error) {
	host := strings.ToLower(strings.Split(baseURL, "/")[2])
	for _, suffix := range []string{".sandbox-quadernoapp.com", ".quadernoapp.com"} {
		if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
			return strings.TrimSuffix(host, suffix), nil
		}
	}
	return "", contract.Errorf(contract.ErrProviderRequest, "Quaderno accountUrl has an unknown host.")
}

func quadernoStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func quadernoNormalizeContact(item map[string]any) map[string]any {
	return map[string]any{
		"id":          quadernoOptionalInt(item["id"]),
		"firstName":   providers.ProviderNullableString(item["first_name"]),
		"lastName":    providers.ProviderNullableString(item["last_name"]),
		"email":       providers.ProviderNullableString(item["email"]),
		"kind":        providers.ProviderNullableString(item["kind"]),
		"country":     providers.ProviderNullableString(item["country"]),
		"processorId": providers.ProviderNullableString(item["processor_id"]),
		"taxStatus":   providers.ProviderNullableString(item["tax_status"]),
		"raw":         item,
	}
}

func quadernoNormalizeProduct(item map[string]any) map[string]any {
	return map[string]any{
		"id":          quadernoOptionalInt(item["id"]),
		"name":        providers.ProviderNullableString(item["name"]),
		"code":        providers.ProviderNullableString(item["code"]),
		"unitCost":    providers.ProviderNullableString(item["unit_cost"]),
		"currency":    providers.ProviderNullableString(item["currency"]),
		"productType": providers.ProviderNullableString(item["product_type"]),
		"taxClass":    providers.ProviderNullableString(item["tax_class"]),
		"raw":         item,
	}
}

func quadernoNormalizeTaxRate(item map[string]any) map[string]any {
	return map[string]any{
		"name":        providers.ProviderNullableString(item["name"]),
		"rate":        providers.ProviderNullableNumber(item["rate"]),
		"taxablePart": providers.ProviderNullableNumber(item["taxable_part"]),
		"country":     providers.ProviderNullableString(item["country"]),
		"region":      providers.ProviderNullableString(item["region"]),
		"taxCode":     providers.ProviderNullableString(item["tax_code"]),
		"taxBehavior": providers.ProviderNullableString(item["tax_behavior"]),
		"taxAmount":   providers.ProviderNullableNumber(item["tax_amount"]),
		"subtotal":    providers.ProviderNullableNumber(item["subtotal"]),
		"totalAmount": providers.ProviderNullableNumber(item["total_amount"]),
		"status":      providers.ProviderNullableString(item["status"]),
		"raw":         item,
	}
}

func quadernoOptionalInt(value any) any {
	if n, ok := providers.ProviderInteger(value); ok {
		return n
	}
	return nil
}

func quadernoPagination(header http.Header) map[string]any {
	link := header.Get("link")
	limit, _ := strconv.Atoi(header.Get("x-ratelimit-limit"))
	remaining, _ := strconv.Atoi(header.Get("x-ratelimit-remaining"))
	reset, _ := strconv.Atoi(header.Get("x-ratelimit-reset"))
	return map[string]any{
		"next": quadernoLinkRel(link, "next"), "previous": quadernoLinkRel(link, "prev"),
		"first": quadernoLinkRel(link, "first"), "last": quadernoLinkRel(link, "last"),
		"rateLimitLimit": limit, "rateLimitRemaining": remaining, "rateLimitReset": reset,
	}
}

func quadernoLinkRel(link, relation string) any {
	target := fmt.Sprintf(`rel="%s"`, relation)
	for _, part := range strings.Split(link, ",") {
		segments := strings.Split(part, ";")
		found := false
		for _, parameter := range segments[1:] {
			if strings.TrimSpace(parameter) == target {
				found = true
			}
		}
		if !found || len(segments) == 0 {
			continue
		}
		urlPart := strings.TrimSpace(segments[0])
		if strings.HasPrefix(urlPart, "<") && strings.HasSuffix(urlPart, ">") {
			return strings.TrimSuffix(strings.TrimPrefix(urlPart, "<"), ">")
		}
	}
	return nil
}
