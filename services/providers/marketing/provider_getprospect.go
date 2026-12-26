package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const getprospectBaseURL = "https://api.getprospect.com"

type getprospectExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGetprospectExecutor() *getprospectExecutor {
	return &getprospectExecutor{client: http.DefaultClient, baseURL: getprospectBaseURL}
}

func (e *getprospectExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ResolveAPIKey(req.Credentials, "GetProspect", providers.APIKeyHeader("apiKey", ""))
	if err != nil {
		return nil, err
	}
	secret := apiKey.HeaderValue
	var path string
	method := http.MethodGet
	var query = url.Values{}
	var body any
	switch req.ActionID {
	case "getprospect.find_email":
		path = "/v2/email-finder"
		fullName := providers.ProviderOptionalString(req.Input, "full_name")
		firstName := providers.ProviderOptionalString(req.Input, "first_name")
		lastName := providers.ProviderOptionalString(req.Input, "last_name")
		domain := providers.ProviderOptionalString(req.Input, "domain")
		company := providers.ProviderOptionalString(req.Input, "company")
		if fullName == "" && (firstName == "" || lastName == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "full_name or first_name and last_name must be provided.")
		}
		if domain == "" && company == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "domain or company must be provided.")
		}
		getprospectAppendQuery(query, req.Input)
	case "getprospect.verify_email", "getprospect.lookup_email":
		path = "/v2/email-verifier"
		if req.ActionID == "getprospect.lookup_email" {
			path = "/public/v1/email/lookup"
		}
		getprospectAppendQuery(query, req.Input)
	case "getprospect.search_leads", "getprospect.search_companies":
		path = "/public/v1/insights/contacts"
		if req.ActionID == "getprospect.search_companies" {
			path = "/public/v1/insights/companies"
		}
		filters, ok := req.Input["filters"].(map[string]any)
		if !ok || len(filters) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters must contain at least one search criterion.")
		}
		method, body = http.MethodPost, filters
		for key, value := range req.Input {
			if key != "filters" {
				getprospectAppendQuery(query, map[string]any{key: value})
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by getprospect.", req.ActionID)
	}
	headers := map[string]string{"accept": "application/json", "apiKey": secret}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: requestURL, Headers: headers, Body: body})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONObject(raw, "GetProspect")
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(getprospectError(status, payload), secret)
	}
	switch req.ActionID {
	case "getprospect.find_email":
		return map[string]any{
			"email":        getprospectString(payload, "email"),
			"status":       getprospectString(payload, "status"),
			"account":      getprospectNullableString(payload, "account"),
			"domain":       getprospectNullableString(payload, "domain"),
			"full_name":    getprospectNullableString(payload, "full_name"),
			"first_name":   getprospectNullableString(payload, "first_name"),
			"last_name":    getprospectNullableString(payload, "last_name"),
			"linkedin_url": getprospectNullableString(payload, "linkedin_url"),
			"raw":          payload,
		}, nil
	case "getprospect.verify_email":
		return map[string]any{
			"email":         getprospectString(payload, "email"),
			"status":        getprospectString(payload, "status"),
			"account":       getprospectString(payload, "account"),
			"domain":        getprospectString(payload, "domain"),
			"domain_status": getprospectString(payload, "domain_status"),
			"smtp_provider": getprospectString(payload, "smtp_provider"),
			"free_email":    getprospectNullableBool(payload, "free_email"),
			"raw":           payload,
		}, nil
	case "getprospect.lookup_email":
		return map[string]any{
			"email":      getprospectString(payload, "email"),
			"status":     getprospectString(payload, "status"),
			"free_email": getprospectNullableBool(payload, "free_email"),
			"full_name":  getprospectNullableString(payload, "full_name"),
			"first_name": getprospectNullableString(payload, "first_name"),
			"last_name":  getprospectNullableString(payload, "last_name"),
			"linkedin":   getprospectArray(payload, "linkedin"),
			"companies":  getprospectArray(payload, "companies"),
			"raw":        payload,
		}, nil
	default:
		data, _ := payload["data"].([]any)
		items := make([]any, 0, len(data))
		for _, item := range data {
			object, _ := item.(map[string]any)
			if object == nil {
				object = map[string]any{}
			}
			items = append(items, getprospectNormalizeItem(object, req.ActionID == "getprospect.search_companies"))
		}
		return map[string]any{"data": items, "meta": getprospectMeta(payload)}, nil
	}
}

func getprospectNormalizeItem(item map[string]any, company bool) map[string]any {
	if company {
		return map[string]any{
			"getProspectId": getprospectString(item, "getProspectId"),
			"name":          getprospectString(item, "name"),
			"domain":        getprospectString(item, "domain"),
			"description":   getprospectNullableString(item, "description"),
			"headquarters":  getprospectNullableString(item, "headquarters"),
			"industry":      getprospectNullableString(item, "industry"),
			"postalCode":    getprospectNullableString(item, "postalCode"),
			"size":          getprospectNullableNumber(item, "size"),
			"linkedin":      getprospectArray(item, "linkedin"),
			"location":      getprospectObject(item, "location"),
			"technologies":  getprospectArray(item, "technologies"),
			"raw":           item,
		}
	}
	return map[string]any{
		"getProspectId": getprospectString(item, "getProspectId"),
		"firstName":     getprospectNullableString(item, "firstName"),
		"lastName":      getprospectNullableString(item, "lastName"),
		"contactInfo":   getprospectNullableString(item, "contactInfo"),
		"summary":       getprospectNullableString(item, "summary"),
		"companies":     getprospectArray(item, "companies"),
		"lastUpdatedAt": getprospectString(item, "lastUpdatedAt"),
		"linkedin":      getprospectArray(item, "linkedin"),
		"geolocation":   getprospectObject(item, "geolocation"),
		"raw":           item,
	}
}

func getprospectMeta(payload map[string]any) map[string]any {
	meta, _ := payload["meta"].(map[string]any)
	sort, _ := meta["sort"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	return map[string]any{
		"totalPages":     getprospectNullableNumber(meta, "totalPages"),
		"totalItems":     getprospectNullableNumber(meta, "totalItems"),
		"savedItems":     getprospectNullableNumber(meta, "savedItems"),
		"pageSize":       getprospectNullableNumber(meta, "pageSize"),
		"page":           getprospectNullableNumber(meta, "page"),
		"sort":           map[string]any{"column": getprospectString(sort, "column"), "order": getprospectString(sort, "order")},
		"additionalInfo": getprospectObject(meta, "additionalInfo"),
	}
}

func getprospectAppendQuery(query url.Values, input map[string]any) {
	for key, value := range input {
		switch typed := value.(type) {
		case nil:
		case []any:
			for _, item := range typed {
				if text := providers.ProviderStringValue(item); text != "" {
					query.Add(key, text)
				}
			}
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case float64:
			query.Set(key, providers.ProviderStringValue(typed))
		case bool:
			query.Set(key, providers.ProviderStringValue(typed))
		}
	}
}

func getprospectString(object map[string]any, key string) string {
	text, _ := object[key].(string)
	return text
}

func getprospectNullableString(object map[string]any, key string) any {
	if text, ok := object[key].(string); ok {
		return text
	}
	return nil
}

func getprospectNullableBool(object map[string]any, key string) any {
	if value, ok := object[key].(bool); ok {
		return value
	}
	return nil
}

func getprospectNullableNumber(object map[string]any, key string) any {
	if value, ok := object[key].(float64); ok {
		return value
	}
	return nil
}

func getprospectArray(object map[string]any, key string) []any {
	items, _ := object[key].([]any)
	if items == nil {
		return []any{}
	}
	return items
}

func getprospectObject(object map[string]any, key string) map[string]any {
	nested, _ := object[key].(map[string]any)
	if nested == nil {
		return map[string]any{}
	}
	return nested
}

func getprospectError(status int, payload map[string]any) error {
	message := "getprospect request failed"
	for _, key := range []string{"message", "error"} {
		if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
	}
	if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
		if text, ok := errors[0].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status == http.StatusPaymentRequired || (status >= 400 && status < 500) {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}
	return providers.ProviderStatusError(status, message)
}
