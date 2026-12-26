package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const finlightBaseURL = "https://api.finlight.me/v2"

var finlightCategories = map[string]bool{
	"markets": true, "economy": true, "business": true, "politics": true,
	"geopolitics": true, "regulation": true, "technology": true, "energy": true,
	"commodities": true, "crypto": true, "health": true, "climate": true, "security": true,
}

type finlightExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFinlightExecutor() *finlightExecutor {
	return &finlightExecutor{client: http.DefaultClient, baseURL: finlightBaseURL}
}

func (e *finlightExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Finlight", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}

	var method, route string
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "finlight.list_sources":
		method, route = http.MethodGet, "/sources"
	case "finlight.search_articles":
		if err := finlightValidateSearch(req.Input); err != nil {
			return nil, err
		}
		method, route, body = http.MethodPost, "/articles", req.Input
	case "finlight.get_article_by_link":
		link, err := providers.ProviderInputString(req.Input, "link")
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "link must be an HTTP or HTTPS URL.")
		}
		for key, value := range req.Input {
			if value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
		method, route = http.MethodGet, "/articles/by-link"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + route
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{
		"X-API-KEY":    auth.HeaderValue,
		"accept":       "application/json",
		"content-type": "application/json",
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := finlightErrorMessage(payload)
		if message == "" {
			message = "Finlight request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if req.ActionID == "finlight.list_sources" {
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Finlight returned an invalid sources response.")
		}
		if _, ok := object["sources"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Finlight returned an invalid sources list.")
		}
		return object, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Finlight returned an invalid response.")
	}
	if req.ActionID == "finlight.search_articles" {
		if _, ok := object["articles"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Finlight response is missing articles.")
		}
	} else if _, ok := object["article"].(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Finlight response is missing the article.")
	}

	return object, nil
}

func finlightValidateSearch(input map[string]any) error {
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil || (ok && value < 1) {
		return contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil || (ok && (value < 1 || value > 100)) {
		return contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 100.")
	}
	if value := providers.ProviderOptionalString(input, "orderBy"); value != "" && value != "publishDate" && value != "createdAt" && value != "revisedDate" {
		return contract.Errorf(contract.ErrInvalidInput, "orderBy must be publishDate, createdAt, or revisedDate.")
	}
	if value := providers.ProviderOptionalString(input, "order"); value != "" && value != "ASC" && value != "DESC" {
		return contract.Errorf(contract.ErrInvalidInput, "order must be ASC or DESC.")
	}
	if categories, ok := input["categories"]; ok && categories != nil {
		list, isArray := categories.([]any)
		if !isArray {
			return contract.Errorf(contract.ErrInvalidInput, "categories must be an array.")
		}
		for _, item := range list {
			category, ok := item.(string)
			if !ok || !finlightCategories[category] {
				return contract.Errorf(contract.ErrInvalidInput, "categories contains an unsupported category.")
			}
		}
	}

	return nil
}

func finlightErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	if list, ok := payload.([]any); ok {
		messages := make([]string, 0, len(list))
		for _, item := range list {
			if message := finlightErrorMessage(item); message != "" {
				messages = append(messages, message)
			}
		}
		return strings.Join(messages, "; ")
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message := finlightErrorMessage(object["message"]); message != "" {
		return message
	}
	if message := finlightErrorMessage(object["errors"]); message != "" {
		return message
	}
	if message, ok := object["error"].(string); ok && message != "" {
		return message
	}
	if constraints, ok := object["constraints"].(map[string]any); ok {
		return finlightErrorMessage(constraints)
	}

	return ""
}
