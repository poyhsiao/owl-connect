package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const planhatDefaultBaseURL = "https://api.planhat.com"

type planhatExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlanhatExecutor() *planhatExecutor {
	return &planhatExecutor{client: http.DefaultClient, baseURL: planhatDefaultBaseURL}
}

var planhatCompanyFields = []string{
	"name", "owner", "coOwner", "externalId", "sourceId", "phase", "status", "domains",
	"tags", "description", "address", "country", "city", "zip", "phonePrimary", "web", "custom",
}

var planhatEnduserFields = []string{
	"email", "companyId", "firstName", "lastName", "name", "externalId", "sourceId",
	"position", "phone", "tags", "featured", "primary", "archived", "otherEmails", "npsUnsubscribed", "custom",
}

func (e *planhatExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Planhat", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Planhat Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "planhat.create_company", "planhat.update_company":
		method, path = http.MethodPost, "/companies"
		if req.ActionID == "planhat.update_company" {
			method = http.MethodPut
			id, err := providers.ProviderInputString(input, "companyId")
			if err != nil {
				return nil, err
			}
			path += "/" + url.PathEscape(id)
		}
		body = planhatBody(input, planhatCompanyFields)
	case "planhat.get_company":
		id, err := providers.ProviderInputString(input, "companyId")
		if err != nil {
			return nil, err
		}
		path = "/companies/" + url.PathEscape(id)
	case "planhat.list_companies":
		path = "/companies"
		query = planhatQuery(input, []string{"companyId", "limit", "offset", "sort", "select"})
	case "planhat.create_enduser", "planhat.update_enduser":
		method, path = http.MethodPost, "/endusers"
		if req.ActionID == "planhat.update_enduser" {
			method = http.MethodPut
			id, err := providers.ProviderInputString(input, "enduserId")
			if err != nil {
				return nil, err
			}
			path += "/" + url.PathEscape(id)
		}
		body = planhatBody(input, planhatEnduserFields)
	case "planhat.get_enduser":
		id, err := providers.ProviderInputString(input, "enduserId")
		if err != nil {
			return nil, err
		}
		path = "/endusers/" + url.PathEscape(id)
	case "planhat.list_endusers":
		path = "/endusers"
		query = planhatQuery(input, []string{"companyId", "limit", "offset", "sort", "select", "archived", "email", "euId"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	var rawBody string
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Planhat request body is invalid.")
		}
		rawBody = string(encoded)
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: headers,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Planhat")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Planhat returned invalid JSON.")
	}
	switch req.ActionID {
	case "planhat.list_companies":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Planhat returned invalid companies payload.")
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			if record, ok := item.(map[string]any); ok {
				out = append(out, planhatNormalizeCompany(record))
			}
		}
		return map[string]any{"companies": out, "count": len(items), "raw": items}, nil
	case "planhat.list_endusers":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Planhat returned invalid end users payload.")
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			if record, ok := item.(map[string]any); ok {
				out = append(out, planhatNormalizeEnduser(record))
			}
		}
		return map[string]any{"endusers": out, "count": len(items), "raw": items}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Planhat returned an invalid object payload.")
		}
		if strings.Contains(req.ActionID, "company") {
			return map[string]any{"company": planhatNormalizeCompany(record), "raw": record}, nil
		}
		return map[string]any{"enduser": planhatNormalizeEnduser(record), "raw": record}, nil
	}
}

func planhatBody(input map[string]any, fields []string) map[string]any {
	body := map[string]any{}
	if properties, ok := input["properties"].(map[string]any); ok {
		for key, value := range properties {
			body[key] = value
		}
	}
	for _, field := range fields {
		if value, exists := input[field]; exists && value != nil {
			body[field] = value
		}
	}
	return body
}

func planhatQuery(input map[string]any, fields []string) url.Values {
	query := url.Values{}
	for _, field := range fields {
		value, exists := input[field]
		if !exists || value == nil {
			continue
		}
		if text, ok := value.(string); ok {
			if text == "" {
				continue
			}
			query.Set(field, text)
		} else {
			query.Set(field, providers.ProviderStringValue(value))
		}
	}
	return query
}

func planhatNormalizeCompany(raw map[string]any) map[string]any {
	id, _ := raw["_id"].(string)
	return map[string]any{
		"id":         id,
		"name":       providers.ProviderNullableString(raw["name"]),
		"externalId": providers.ProviderNullableString(raw["externalId"]),
		"sourceId":   providers.ProviderNullableString(raw["sourceId"]),
		"status":     providers.ProviderNullableString(raw["status"]),
		"phase":      providers.ProviderNullableString(raw["phase"]),
		"raw":        raw,
	}
}

func planhatNormalizeEnduser(raw map[string]any) map[string]any {
	id, _ := raw["_id"].(string)
	return map[string]any{
		"id":          id,
		"email":       providers.ProviderNullableString(raw["email"]),
		"name":        providers.ProviderNullableString(raw["name"]),
		"firstName":   providers.ProviderNullableString(raw["firstName"]),
		"lastName":    providers.ProviderNullableString(raw["lastName"]),
		"companyId":   providers.ProviderNullableString(raw["companyId"]),
		"companyName": providers.ProviderNullableString(raw["companyName"]),
		"externalId":  providers.ProviderNullableString(raw["externalId"]),
		"sourceId":    providers.ProviderNullableString(raw["sourceId"]),
		"raw":         raw,
	}
}
