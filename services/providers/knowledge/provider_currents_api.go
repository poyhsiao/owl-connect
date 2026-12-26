package knowledge

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const currentsAPIDefaultBaseURL = "https://api.currentsapi.services"

type currentsAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCurrentsAPIExecutor() *currentsAPIExecutor {
	return &currentsAPIExecutor{client: http.DefaultClient, baseURL: currentsAPIDefaultBaseURL}
}

func (e *currentsAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "currents_api.get_latest_news":
		path = "/v2/latest-news"
		if err := currentsAPIOptionalQuery(query, req.Input, "language", "country", "category", "type", "domain", "domain_not"); err != nil {
			return nil, err
		}
		if err := currentsAPIPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "currents_api.search_news":
		path = "/v2/search"
		if req.Input["cursor"] != nil && req.Input["page_number"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "cursor cannot be combined with page_number")
		}
		if err := currentsAPIOptionalQuery(query, req.Input,
			"keywords", "language", "country", "category", "start_date", "end_date",
			"type", "domain", "domain_not", "author",
		); err != nil {
			return nil, err
		}
		if err := currentsAPIPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "currents_api.list_available_languages":
		path = "/v2/available/languages"
	case "currents_api.list_available_regions":
		path = "/v2/available/regions"
	case "currents_api.list_available_categories":
		path = "/v2/available/categories"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Currents API", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path + currentsAPIQuerySuffix(query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Currents API returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(currentsAPIErrorMessage(payload, status), secret))
	}
	return payload, nil
}

func currentsAPIOptionalQuery(query url.Values, input map[string]any, fields ...string) error {
	for _, field := range fields {
		switch value := input[field].(type) {
		case nil:
		case string:
			if strings.TrimSpace(value) != "" {
				query.Set(field, value)
			}
		default:
			return contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", field)
		}
	}
	return nil
}

func currentsAPIPageQuery(query url.Values, input map[string]any) error {
	for _, field := range []string{"page_number", "page_size"} {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return err
		}
		if ok {
			if value < 1 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
			}
			query.Set(field, strconv.Itoa(value))
		}
	}
	return currentsAPIOptionalQuery(query, input, "cursor")
}

func currentsAPIQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func currentsAPIErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("Currents API request failed with %d", status)
	}
	for _, key := range []string{"message", "error", "description"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return fmt.Sprintf("Currents API request failed with %d", status)
}
