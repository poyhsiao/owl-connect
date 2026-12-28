package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mendeleyAPIBaseURL = "https://api.mendeley.com"

type MendeleyRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var mendeleyRequiredFields = map[string][]string{
	"mendeley.create_document":      []string{"title", "type"},
	"mendeley.delete_document":      nil,
	"mendeley.get_catalog_document": nil,
	"mendeley.get_document":         []string{"documentId"},
	"mendeley.list_documents":       nil,
	"mendeley.search_catalog":       []string{"query"},
	"mendeley.update_document":      []string{"documentId"},
}

var mendeleyRoutes = map[string]MendeleyRoute{
	"mendeley.create_document": {
		Method: "POST",
		Path:   "/documents",
	},
	"mendeley.delete_document": {
		Method: "DELETE",
		Path:   "/documents/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"mendeley.get_catalog_document": {
		Method: "GET",
		Path:   "/catalog/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"mendeley.get_document": {
		Method: "GET",
		Path:   "/documents/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Query: []string{"view"},
	},
	"mendeley.list_documents": {
		Method: "GET",
		Path:   "/documents",
		Query:  []string{"view", "modifiedSince", "deletedSince", "limit", "sort", "order", "marker"},
		QueryMap: map[string]string{
			"group_id": "groupId",
		},
	},
	"mendeley.search_catalog": {
		Method: "GET",
		Path:   "/search/catalog",
		Query:  []string{"query", "limit", "marker"},
	},
	"mendeley.update_document": {
		Method: "PATCH",
		Path:   "/documents/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
}

type MendeleyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMendeleyExecutor() *MendeleyExecutor {
	return &MendeleyExecutor{client: http.DefaultClient, baseURL: mendeleyAPIBaseURL}
}

func (e *MendeleyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := mendeleyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Mendeley")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range mendeleyRequiredFields[req.ActionID] {
		if err := mendeleyRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := mendeleyRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := mendeleyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := mendeleyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/vnd.mendeley-document.1+json", "authorization": tokenType + " " + secret}

	body, err := mendeleyCustomBody(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(mendeleyStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Mendeley"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Mendeley"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func mendeleyBuildBody(input map[string]any, route MendeleyRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func mendeleyRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func mendeleyPathValue(input map[string]any, name string) (string, error) {
	if err := mendeleyRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func mendeleyStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func mendeleyCustomBody(action string, input map[string]any) (any, error) {
	if action != "mendeley.create_document" && action != "mendeley.update_document" {
		return nil, nil
	}
	payload := providers.ProviderCompactMap(map[string]any{
		"title": input["title"], "type": input["type"], "source": input["source"],
		"year": input["year"], "abstract": input["abstract"], "identifiers": input["identifiers"],
		"tags": input["tags"], "authors": input["authors"],
	})
	if len(payload) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "at least one document field is required.")
	}
	return payload, nil
}
