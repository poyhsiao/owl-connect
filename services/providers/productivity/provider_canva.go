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

const canvaAPIBaseURL = "https://api.canva.com/rest"

type CanvaRoute struct {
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

var canvaRequiredFields = map[string][]string{
	"canva.create_design":               nil,
	"canva.create_design_export_job":    nil,
	"canva.create_folder":               nil,
	"canva.create_url_asset_upload_job": nil,
	"canva.get_asset":                   nil,
	"canva.get_current_user":            nil,
	"canva.get_design":                  nil,
	"canva.get_design_export_formats":   nil,
	"canva.get_design_export_job":       nil,
	"canva.get_url_asset_upload_job":    nil,
	"canva.list_designs":                nil,
	"canva.list_folder_items":           []string{"folderId"},
	"canva.move_folder_item":            nil,
}

var canvaRoutes = map[string]CanvaRoute{
	"canva.create_design": {
		Method: "POST",
		Path:   "/v1/designs",
	},
	"canva.create_design_export_job": {
		Method: "POST",
		Path:   "/v1/exports",
	},
	"canva.create_folder": {
		Method: "POST",
		Path:   "/v1/folders",
	},
	"canva.create_url_asset_upload_job": {
		Method: "POST",
		Path:   "/v1/url-asset-uploads",
	},
	"canva.get_asset": {
		Method:   "GET",
		Path:     "/v1/assets/{assetId}",
		PathKeys: []string{"assetId"},
	},
	"canva.get_current_user": {
		Method: "GET",
		Path:   "/v1/users/me",
	},
	"canva.get_design": {
		Method:   "GET",
		Path:     "/v1/designs/{designId}",
		PathKeys: []string{"designId"},
	},
	"canva.get_design_export_formats": {
		Method:   "GET",
		Path:     "/v1/designs/{designId}/export-formats",
		PathKeys: []string{"designId"},
	},
	"canva.get_design_export_job": {
		Method:   "GET",
		Path:     "/v1/exports/{exportId}",
		PathKeys: []string{"exportId"},
	},
	"canva.get_url_asset_upload_job": {
		Method:   "GET",
		Path:     "/v1/url-asset-uploads/{jobId}",
		PathKeys: []string{"jobId"},
	},
	"canva.list_designs": {
		Method: "GET",
		Path:   "/v1/designs",
		Query:  []string{"query", "continuation", "ownership", "limit"},
		QueryMap: map[string]string{
			"sort_by": "sortBy",
		},
	},
	"canva.list_folder_items": {
		Method:   "GET",
		Path:     "/v1/folders/{folderId}/items",
		PathKeys: []string{"folderId"},
		Query:    []string{"continuation", "limit", "itemTypes", "sortBy", "pinStatus"},
	},
	"canva.move_folder_item": {
		Method: "POST",
		Path:   "/v1/folders/move",
	},
}

type CanvaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCanvaExecutor() *CanvaExecutor {
	return &CanvaExecutor{client: http.DefaultClient, baseURL: canvaAPIBaseURL}
}

func (e *CanvaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := canvaRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Canva")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range canvaRequiredFields[req.ActionID] {
		if err := canvaRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := canvaRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := canvaPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := canvaPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := canvaBodyForAction(req.ActionID, input)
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
		return nil, providers.ProviderRedactError(canvaStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Canva"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Canva"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func canvaBuildBody(input map[string]any, route CanvaRoute, secret string) (any, error) {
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

func canvaRequireField(input map[string]any, name string) error {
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

func canvaPathValue(input map[string]any, name string) (string, error) {
	if err := canvaRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func canvaStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func canvaBodyForAction(action string, input map[string]any) (any, error) {
	payload := map[string]any{}
	switch action {
	case "canva.create_design":
		if v, ok := input["designType"]; ok && v != nil {
			payload["design_type"] = v
		}
		if v, ok := input["width"]; ok && v != nil {
			payload["width"] = v
		}
		if v, ok := input["height"]; ok && v != nil {
			payload["height"] = v
		}
		if v, ok := input["name"]; ok && v != nil {
			payload["title"] = v
		}
	case "canva.create_folder":
		payload["name"] = input["name"]
		payload["parent_folder_id"] = input["parentFolderId"]
	case "canva.move_folder_item":
		payload["item_id"] = input["itemId"]
		payload["to_folder_id"] = input["toFolderId"]
	case "canva.create_design_export_job":
		payload["design_id"] = input["designId"]
		if v, ok := input["format"].(map[string]any); ok {
			payload["format"] = v
		}
	case "canva.create_url_asset_upload_job":
		payload["name"] = input["name"]
		payload["url"] = input["url"]
	default:
		return nil, nil
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}
