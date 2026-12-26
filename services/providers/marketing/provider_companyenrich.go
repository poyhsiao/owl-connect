package marketing

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const companyenrichAPIBaseURL = "https://api.companyenrich.com"

// CompanyenrichExecutor implements CompanyEnrich user, enrichment, search, count and similarity actions.
type CompanyenrichExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCompanyenrichExecutor() *CompanyenrichExecutor {
	return &CompanyenrichExecutor{client: http.DefaultClient, baseURL: companyenrichAPIBaseURL}
}

func (e *CompanyenrichExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var method, path string
	var query url.Values
	var body map[string]any
	method = http.MethodGet

	switch req.ActionID {
	case "companyenrich.get_current_user":
		path = "/me"
	case "companyenrich.enrich_company_by_domain":
		path = "/companies/enrich"
		query = companyenrichQuery(req.Input, "domain", "expand")
	case "companyenrich.enrich_company_by_properties":
		if err := companyenrichAssertProperties(req.Input); err != nil {
			return nil, err
		}
		path, method = "/companies/enrich", http.MethodPost
		body = companyenrichBodyWithoutExpand(req.Input)
		query = companyenrichQuery(req.Input, "expand")
	case "companyenrich.search_companies":
		path, method = "/companies/search", http.MethodPost
		body = companyenrichBodyWithoutExpand(req.Input)
		query = companyenrichQuery(req.Input, "expand")
	case "companyenrich.count_companies":
		path, method, body = "/companies/search/count", http.MethodPost, req.Input
	case "companyenrich.find_similar_companies":
		path, method = "/companies/similar", http.MethodPost
		body = companyenrichBodyWithoutExpand(req.Input)
		query = companyenrichQuery(req.Input, "expand")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CompanyEnrich", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "CompanyEnrich", providers.JSONAPIRequest{
		Method:             method,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		Body:               body,
		ErrorMessageFields: []string{"detail", "title", "message"},
	})
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "companyenrich.get_current_user", "companyenrich.enrich_company_by_domain", "companyenrich.enrich_company_by_properties":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CompanyEnrich returned a non-object JSON response.")
		}
		if req.ActionID == "companyenrich.get_current_user" {
			return map[string]any{"user": record}, nil
		}
		return map[string]any{"company": record}, nil
	case "companyenrich.count_companies":
		count, ok := payload.(float64)
		if !ok || count != float64(int(count)) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CompanyEnrich count response must be an integer.")
		}
		return map[string]any{"count": int(count)}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CompanyEnrich returned a non-object JSON response.")
		}
		items, ok := record["items"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CompanyEnrich items must be an array.")
		}
		out := map[string]any{
			"companies": items,
			"pagination": map[string]any{
				"page":       record["page"],
				"totalPages": record["totalPages"],
				"totalItems": record["totalItems"],
			},
		}
		if req.ActionID == "companyenrich.find_similar_companies" {
			out["metadata"] = providers.ProviderNullableObject(record["metadata"])
		}
		return out, nil
	}
}

func companyenrichQuery(input map[string]any, names ...string) url.Values {
	query := url.Values{}
	for _, name := range names {
		switch value := input[name].(type) {
		case nil:
			continue
		case string:
			if value != "" {
				query.Set(name, value)
			}
		case []any:
			for _, item := range value {
				if text := providers.ProviderStringValue(item); text != "" {
					query.Add(name, text)
				}
			}
		default:
			query.Set(name, providers.ProviderStringValue(value))
		}
	}

	return query
}

func companyenrichBodyWithoutExpand(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if key != "expand" {
			body[key] = value
		}
	}

	return body
}

func companyenrichAssertProperties(input map[string]any) error {
	for _, field := range []string{"name", "linkedinUrl", "linkedinId", "twitterUrl", "facebookUrl", "instagramUrl", "youTubeUrl"} {
		if providers.ProviderOptionalString(input, field) != "" {
			return nil
		}
	}

	return contract.Errorf(contract.ErrInvalidInput, "name, linkedinUrl, linkedinId, twitterUrl, facebookUrl, instagramUrl, or youTubeUrl must be provided.")
}
