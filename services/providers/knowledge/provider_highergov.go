package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const highergovDefaultBaseURL = "https://www.highergov.com/api-external/"

type highergovExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHighergovExecutor() *highergovExecutor {
	return &highergovExecutor{client: http.DefaultClient, baseURL: highergovDefaultBaseURL}
}

func (e *highergovExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "HigherGov", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "highergov.")
	path := map[string]string{
		"list_opportunities": "opportunity/",
		"list_contracts":     "contract/",
		"list_agencies":      "agency/",
		"list_naics_codes":   "naics/",
	}[action]
	if path == "" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	query := url.Values{}
	for key, value := range req.Input {
		switch typed := value.(type) {
		case string:
			query.Set(key, typed)
		case int:
			query.Set(key, strconv.Itoa(typed))
		case float64:
			query.Set(key, providers.ProviderStringValue(typed))
		}
	}
	if page, ok, err := providers.ProviderOptionalInt(req.Input, "page_number"); err != nil {
		return nil, err
	} else if ok && page < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "page_number must be at least 1.")
	}
	if size, ok, err := providers.ProviderOptionalInt(req.Input, "page_size"); err != nil {
		return nil, err
	} else if ok && (size < 1 || size > 100) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "page_size must be between 1 and 100.")
	}

	target := e.baseURL
	if !strings.HasSuffix(target, "/") {
		target += "/"
	}
	target += path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "HigherGov", auth, secret, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, err
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HigherGov response must be an object.")
	}
	results, ok := object["results"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HigherGov response missing results array.")
	}
	meta, _ := object["meta"].(map[string]any)
	pagination, _ := meta["pagination"].(map[string]any)
	links, _ := object["links"].(map[string]any)
	sanitized := map[string]any{}
	for _, key := range []string{"first", "last", "next", "prev"} {
		if value, exists := links[key]; exists && value != nil {
			text, ok := value.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "HigherGov links.%s must be a string or null.", key)
			}
			parsed, err := url.Parse(text)
			if err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "HigherGov links.%s is invalid.", key)
			}
			linkQuery := parsed.Query()
			linkQuery.Del(auth.QueryName)
			parsed.RawQuery = linkQuery.Encode()
			sanitized[key] = parsed.String()
		} else {
			sanitized[key] = nil
		}
	}

	return map[string]any{
		"results": results,
		"meta": map[string]any{
			"pagination": map[string]any{
				"page": pagination["page"], "pages": pagination["pages"], "count": pagination["count"],
			},
		},
		"links": sanitized,
	}, nil
}
