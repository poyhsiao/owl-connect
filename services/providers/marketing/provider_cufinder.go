package marketing

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cufinderDefaultBaseURL = "https://api.cufinder.io/v3"

type cufinderExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCufinderExecutor() *cufinderExecutor {
	return &cufinderExecutor{client: http.DefaultClient, baseURL: cufinderDefaultBaseURL}
}

func (e *cufinderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	body := map[string]any{}
	outputKey := ""
	switch req.ActionID {
	case "cufinder.find_company_domain":
		path, outputKey = "/companies/name-to-domain", "domain"
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		body["name"] = name
		if code, ok := req.Input["countryCode"].(string); ok && strings.TrimSpace(code) != "" {
			body["country_code"] = strings.ToUpper(strings.TrimSpace(code))
		}
		if address, ok := req.Input["address"].(string); ok && strings.TrimSpace(address) != "" {
			body["address"] = strings.TrimSpace(address)
		}
	case "cufinder.find_company_name":
		path, outputKey = "/companies/domain-to-name", "name"
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		body["domain"] = domain
	case "cufinder.enrich_company":
		path, outputKey = "/companies/enrich", "company"
		if query, ok := req.Input["query"].(string); ok && strings.TrimSpace(query) != "" {
			body["query"] = strings.TrimSpace(query)
		}
	case "cufinder.enrich_person":
		path, outputKey = "/people/enrich-by-name", "person"
		if name, ok := req.Input["fullName"].(string); ok && strings.TrimSpace(name) != "" {
			body["full_name"] = strings.TrimSpace(name)
		}
		if company, ok := req.Input["company"].(string); ok && strings.TrimSpace(company) != "" {
			body["company"] = strings.TrimSpace(company)
		}
	case "cufinder.enrich_person_by_email":
		path, outputKey = "/people/enrich-by-email", "person"
		if email, ok := req.Input["email"].(string); ok && strings.TrimSpace(email) != "" {
			body["email"] = strings.TrimSpace(email)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CUFinder", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "cufinder returned malformed JSON")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "cufinder response must be an object")
	}
	if status < 200 || status >= 300 || record["success"] != true {
		return nil, cufinderStatusError(status, record, secret)
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "cufinder data must be an object")
	}
	meta, _ := record["meta"].(map[string]any)
	if meta == nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "cufinder metadata must be an object")
	}
	result := map[string]any{"meta": meta}
	switch outputKey {
	case "domain", "name":
		value, ok := data[outputKey].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "cufinder data."+outputKey+" must be a string")
		}
		result[outputKey] = value
	default:
		value, ok := data[outputKey].(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "cufinder "+outputKey+" must be an object")
		}
		result[outputKey] = value
	}
	return result, nil
}

func cufinderStatusError(status int, record map[string]any, secret string) error {
	errorRecord, _ := record["error"].(map[string]any)
	code, _ := errorRecord["code"].(string)
	message, _ := errorRecord["message"].(string)
	message = providers.ProviderRedactKey(strings.TrimSpace(message), secret)
	if message == "" {
		message = fmt.Sprintf("cufinder request failed with status %d", status)
	}
	switch code {
	case "invalid_request", "validation_failed", "not_found":
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case "rate_limited":
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
