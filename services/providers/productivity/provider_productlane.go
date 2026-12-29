package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const productlaneAPIBaseURL = "https://productlane.com/api/v2"

type productlaneExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProductlaneExecutor() *productlaneExecutor {
	return &productlaneExecutor{client: http.DefaultClient, baseURL: productlaneAPIBaseURL}
}

var productlaneActionNames = map[string]bool{
	"productlane.create_company":             true,
	"productlane.create_contact":             true,
	"productlane.delete_company":             true,
	"productlane.delete_contact":             true,
	"productlane.get_authenticated_identity": true,
	"productlane.get_company":                true,
	"productlane.get_contact":                true,
	"productlane.list_companies":             true,
	"productlane.list_contacts":              true,
	"productlane.update_company":             true,
	"productlane.update_contact":             true,
}

func (e *productlaneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !productlaneActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Productlane", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "productlane.get_authenticated_identity":
		path = "/me"
	case "productlane.list_companies":
		path = "/companies"
		productlaneQuery(query, req.Input, []string{
			"limit", "cursor", "external_id", "domain", "name_contains", "status_id", "tier_id",
			"size_gte", "size_lte", "revenue_gte", "revenue_lte", "created_after", "created_before",
			"updated_after", "updated_before",
		})
	case "productlane.create_company":
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/companies", productlaneBody(req.Input)
	case "productlane.list_contacts":
		path = "/contacts"
		productlaneQuery(query, req.Input, []string{
			"limit", "cursor", "email", "name_contains", "company_id", "created_after", "created_before",
			"updated_after", "updated_before",
		})
	case "productlane.create_contact", "productlane.update_contact":
		if err := productlaneCompanySelector(req.Input); err != nil {
			return nil, err
		}
		if req.ActionID == "productlane.create_contact" {
			if _, err := providers.ProviderInputString(req.Input, "email"); err != nil {
				return nil, err
			}
			method, path, body = http.MethodPost, "/contacts", productlaneBody(req.Input)
		} else {
			id, err := providers.ProviderInputString(req.Input, "id")
			if err != nil {
				return nil, err
			}
			method, path = http.MethodPatch, "/contacts/"+providers.JSEncode(id)
			body = productlaneBodyWithoutID(req.Input)
		}
	case "productlane.update_company":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPatch, "/companies/"+providers.JSEncode(id)
		body = productlaneBodyWithoutID(req.Input)
	case "productlane.get_company", "productlane.delete_company", "productlane.get_contact", "productlane.delete_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		resource := "companies"
		if strings.HasSuffix(req.ActionID, "_contact") {
			resource = "contacts"
		}
		path = "/" + resource + "/" + providers.JSEncode(id)
		if strings.HasPrefix(req.ActionID, "productlane.delete_") {
			method = http.MethodDelete
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "Authorization": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if status == http.StatusGone {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func productlaneQuery(query url.Values, input map[string]any, keys []string) {
	for _, key := range keys {
		value := input[key]
		if value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(key, typed)
			}
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(typed))
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		}
	}
}

func productlaneBody(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}
	return body
}

func productlaneBodyWithoutID(input map[string]any) map[string]any {
	body := productlaneBody(input)
	delete(body, "id")
	return body
}

func productlaneCompanySelector(input map[string]any) error {
	count := 0
	for _, key := range []string{"company_id", "company_name", "company_external_id"} {
		if input[key] != nil {
			count++
		}
	}
	if count > 1 {
		return contract.Errorf(contract.ErrInvalidInput, "Provide at most one of company_id, company_name, or company_external_id.")
	}
	return nil
}
