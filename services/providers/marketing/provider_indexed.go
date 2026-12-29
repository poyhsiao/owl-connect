package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const indexedBaseURL = "https://indexed.vc/api/v1"

// indexedExecutor implements Indexed company lookup and search actions.
type indexedExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIndexedExecutor() *indexedExecutor {
	return &indexedExecutor{client: http.DefaultClient, baseURL: indexedBaseURL}
}

func (e *indexedExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	var body any
	query := url.Values{}
	input := req.Input
	switch req.ActionID {
	case "indexed.lookup_company_by_domain":
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		path, query = "/companies", url.Values{"domain": {domain}}
	case "indexed.lookup_companies_by_domains":
		domains, ok := input["domains"].([]any)
		if !ok || len(domains) == 0 || len(domains) > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "domains must be an array of 1 to 100 strings.")
		}
		for _, item := range domains {
			if _, ok := item.(string); !ok || strings.TrimSpace(item.(string)) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "domains must contain non-empty strings.")
			}
		}
		path, body = "/companies/lookup", map[string]any{"domains": domains}
	case "indexed.search_companies":
		path = "/companies"
		if err := indexedSearchQuery(input, query); err != nil {
			return nil, err
		}
	case "indexed.get_company":
		slug, err := providers.ProviderInputString(input, "slug")
		if err != nil {
			return nil, err
		}
		path = "/companies/" + providers.JSEncode(slug)
		if depth := providers.ProviderOptionalString(input, "depth"); depth != "" {
			switch depth {
			case "slim", "standard", "full":
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "depth must be slim, standard or full.")
			}
			query.Set("depth", depth)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Indexed", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := indexedPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(indexedStatusError(status, indexedMessage(payload, status), payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Indexed response must be an object.")
	}
	return record, nil
}

func indexedSearchQuery(input map[string]any, query url.Values) error {
	for _, field := range []string{"q", "updatedSince", "cursor"} {
		if text := providers.ProviderOptionalString(input, field); text != "" {
			key := field
			if field == "updatedSince" {
				key = "updated_since"
			}
			query.Set(key, text)
		}
	}
	for _, field := range []string{"industries", "countries", "employees", "operatingStatus"} {
		if value, ok := input[field].([]any); ok && len(value) > 0 {
			values := make([]string, 0, len(value))
			for _, item := range value {
				text, ok := item.(string)
				if !ok || strings.TrimSpace(text) == "" {
					return contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", field)
				}
				values = append(values, text)
			}
			query.Set(field, strings.Join(values, ","))
		}
	}
	if reveal := providers.ProviderOptionalString(input, "revealStatus"); reveal != "" {
		switch reveal {
		case "all", "revealed", "unrevealed":
		default:
			return contract.Errorf(contract.ErrInvalidInput, "revealStatus must be all, revealed or unrevealed.")
		}
		query.Set("reveal_status", reveal)
	}
	if sort := providers.ProviderOptionalString(input, "sort"); sort != "" {
		switch sort {
		case "total_funding_raised", "name", "last_funding_date", "last_funding_amount", "founded_year", "data_completeness_score":
		default:
			return contract.Errorf(contract.ErrInvalidInput, "sort is not a valid Indexed sort field.")
		}
		query.Set("sort", sort)
	}
	if order := providers.ProviderOptionalString(input, "order"); order != "" {
		if order != "asc" && order != "desc" {
			return contract.Errorf(contract.ErrInvalidInput, "order must be asc or desc.")
		}
		query.Set("order", order)
	}
	for _, field := range []string{"minFunding", "maxFunding", "minCompleteness", "page", "limit"} {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		switch field {
		case "minFunding", "maxFunding":
			if value < 0 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be at least 0.", field)
			}
		case "minCompleteness":
			if value < 0 || value > 64 {
				return contract.Errorf(contract.ErrInvalidInput, "minCompleteness must be from 0 to 64.")
			}
		case "page":
			if value < 1 {
				return contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
			}
		case "limit":
			if value < 1 || value > 100 {
				return contract.Errorf(contract.ErrInvalidInput, "limit must be from 1 to 100.")
			}
		}
		query.Set(field, strconv.Itoa(value))
	}
	return nil
}

func indexedPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func indexedMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["error"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return "Indexed request failed with HTTP " + strconv.Itoa(status)
}

func indexedStatusError(status int, message string, payload any) error {
	if record, ok := payload.(map[string]any); ok {
		if code, ok := record["code"].(string); ok && code == "TIER_UPGRADE_REQUIRED" &&
			(status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return &contract.RuntimeError{Code: "invalid_input", Status: http.StatusBadRequest, Message: message}
		}
	}
	switch {
	case status == http.StatusPaymentRequired:
		return &contract.RuntimeError{Code: "insufficient_credit", Status: status, Message: message}
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}
