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

const confluenceAPIBaseURL = "https://api.atlassian.com"

type ConfluenceRoute struct {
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

var confluenceRequiredFields = map[string][]string{
	"confluence.create_page":    []string{"spaceId", "title", "body"},
	"confluence.get_page":       []string{"pageId"},
	"confluence.list_spaces":    nil,
	"confluence.search_content": []string{"cql"},
	"confluence.update_page":    []string{"pageId", "title", "versionNumber"},
}

var confluenceRoutes = map[string]ConfluenceRoute{
	"confluence.create_page": {
		Method: "POST",
		Path:   "/wiki/api/v2/pages",
	},
	"confluence.get_page": {
		Method: "GET",
		Path:   "/wiki/api/v2/pages/{pageId}",
		PathMap: map[string]string{
			"{pageId}": "pageId",
		},
		QueryMap: map[string]string{
			"body-format": "bodyFormat",
		},
	},
	"confluence.list_spaces": {
		Method: "GET",
		Path:   "/wiki/api/v2/spaces",
		Query:  []string{"limit", "cursor", "type", "status"},
	},
	"confluence.search_content": {
		Method: "GET",
		Path:   "/wiki/rest/api/search",
		Query:  []string{"cql", "limit", "cursor"},
	},
	"confluence.update_page": {
		Method: "PUT",
		Path:   "/wiki/api/v2/pages/{pageId}",
		PathMap: map[string]string{
			"{pageId}": "pageId",
		},
	},
}

type ConfluenceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewConfluenceExecutor() *ConfluenceExecutor {
	return &ConfluenceExecutor{client: http.DefaultClient, baseURL: confluenceAPIBaseURL}
}

func (e *ConfluenceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := confluenceRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Confluence")
	if err != nil {
		return nil, err
	}

	cloudID := strings.TrimSpace(oauthValues["cloudId"])
	if cloudID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Confluence Connection credential needs a cloudId.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range confluenceRequiredFields[req.ActionID] {
		if err := confluenceRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := confluenceRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := confluencePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := confluencePathValue(input, key)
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

	target := strings.TrimRight(e.baseURL+"/ex/confluence/"+providers.JSEncode(cloudID), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	var body any
	var buildErr error
	switch req.ActionID {
	case "confluence.create_page":
		body, buildErr = confluencePageBody(input, true)
	case "confluence.update_page":
		body, buildErr = confluencePageBody(input, false)
	default:
		body, buildErr = confluenceBuildBody(input, route, secret)
	}
	if buildErr != nil {
		return nil, providers.ProviderRedactError(buildErr, secret)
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
		return nil, providers.ProviderRedactError(confluenceStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Confluence"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Confluence"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func confluenceBuildBody(input map[string]any, route ConfluenceRoute, secret string) (any, error) {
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

func confluenceRequireField(input map[string]any, name string) error {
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

func confluencePathValue(input map[string]any, name string) (string, error) {
	if err := confluenceRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func confluenceStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func confluencePageBody(input map[string]any, create bool) (any, error) {
	payload := map[string]any{}
	status := providers.ProviderOptionalString(input, "status")
	if status == "" {
		status = "current"
	}
	payload["status"] = status
	if create {
		payload["spaceId"] = providers.ProviderOptionalString(input, "spaceId")
		payload["title"] = providers.ProviderOptionalString(input, "title")
		if parentID := providers.ProviderOptionalString(input, "parentId"); parentID != "" {
			payload["parentId"] = parentID
		}
	} else {
		payload["id"] = providers.ProviderOptionalString(input, "pageId")
		payload["title"] = providers.ProviderOptionalString(input, "title")
	}
	representation := providers.ProviderOptionalString(input, "bodyRepresentation")
	if representation == "" {
		representation = "storage"
	}
	if value, ok := input["body"]; ok && value != nil {
		payload["body"] = map[string]any{"representation": representation, "value": value}
	}
	if !create {
		version := map[string]any{"number": 1}
		if n, ok, err := providers.ProviderOptionalInt(input, "versionNumber"); err != nil {
			return nil, err
		} else if ok {
			version["number"] = n
		}
		if message := providers.ProviderOptionalString(input, "versionMessage"); message != "" {
			version["message"] = message
		}
		if minor, ok := input["minorEdit"]; ok && minor != nil {
			version["minorEdit"] = minor
		}
		payload["version"] = version
	}
	return payload, nil
}
