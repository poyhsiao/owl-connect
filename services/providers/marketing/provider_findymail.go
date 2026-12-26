package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const findymailDefaultBaseURL = "https://app.findymail.com"

type findymailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFindymailExecutor() *findymailExecutor {
	return &findymailExecutor{client: http.DefaultClient, baseURL: findymailDefaultBaseURL}
}

func (e *findymailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Findymail", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	var body map[string]any
	key := ""
	arrayKeys := []string{}

	switch req.ActionID {
	case "findymail.get_credits":
		path, key = "/api/credits", "credits"
	case "findymail.verify_email":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodPost, "/api/verify", "verification"
		body = map[string]any{"email": email}
	case "findymail.search_by_name":
		name := providers.ProviderOptionalString(req.Input, "name")
		firstName := providers.ProviderOptionalString(req.Input, "firstName")
		lastName := providers.ProviderOptionalString(req.Input, "lastName")
		if name == "" && (firstName == "" || lastName == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "search_by_name requires name or both firstName and lastName.")
		}
		if name == "" {
			name = firstName + " " + lastName
		}
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodPost, "/api/search/name", "contact"
		body = map[string]any{"name": name, "domain": domain}
	case "findymail.search_domain":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		method, path, key, arrayKeys = http.MethodPost, "/api/search/domain", "contacts", []string{"contacts", "data", "emails"}
		body = map[string]any{"domain": domain}
	case "findymail.search_employees":
		domain := providers.ProviderOptionalString(req.Input, "domain")
		companyName := providers.ProviderOptionalString(req.Input, "companyName")
		if domain == "" && companyName == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "search_employees requires domain or companyName.")
		}
		method, path, key, arrayKeys = http.MethodPost, "/api/search/employees", "employees", []string{"employees", "contacts", "data"}
		body = map[string]any{}
		if domain != "" {
			body["domain"] = domain
		}
		if companyName != "" {
			body["company_name"] = companyName
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			body["limit"] = limit
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "Content-Type": "application/json"},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(findymailErrorMessage(value), secret))
	}
	record, ok := value.(map[string]any)
	if !ok {
		record = map[string]any{}
	}
	if len(arrayKeys) > 0 {
		items := []any{}
		for _, field := range arrayKeys {
			if list, ok := record[field].([]any); ok {
				items = list
				break
			}
		}
		return map[string]any{key: items, "raw": value}, nil
	}
	if key == "contact" {
		contact := record["contact"]
		if contact == nil {
			contact = map[string]any{}
		}
		return map[string]any{"contact": contact, "raw": value}, nil
	}

	return map[string]any{key: record, "raw": value}, nil
}

func findymailErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}
