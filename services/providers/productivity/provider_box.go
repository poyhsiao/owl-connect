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

const boxAPIBaseURL = "https://api.box.com/2.0"

type BoxRoute struct {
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

var boxRequiredFields = map[string][]string{
	"box.create_folder":              []string{"name", "parentFolderId"},
	"box.delete_file":                []string{"fileId"},
	"box.delete_folder":              []string{"folderId"},
	"box.download_file":              []string{"fileId"},
	"box.get_current_user":           nil,
	"box.get_file":                   []string{"fileId"},
	"box.get_folder":                 []string{"folderId"},
	"box.list_folder_items":          []string{"folderId"},
	"box.list_folder_items_continue": []string{"folderId", "marker"},
	"box.search":                     []string{"query"},
	"box.update_file":                []string{"fileId"},
	"box.update_folder":              []string{"folderId"},
	"box.upload_file":                []string{"file", "name", "parentFolderId"},
}

var boxRoutes = map[string]BoxRoute{
	"box.create_folder": {
		Method: "POST",
		Path:   "/folders",
	},
	"box.delete_file": {
		Method:   "DELETE",
		Path:     "/files/{fileId}",
		PathKeys: []string{"fileId"},
	},
	"box.delete_folder": {
		Method:   "DELETE",
		Path:     "/folders/{folderId}",
		PathKeys: []string{"folderId"},
		Query:    []string{"recursive"},
	},
	"box.download_file": {
		Method:   "GET",
		Path:     "/files/{fileId}/content",
		PathKeys: []string{"fileId"},
	},
	"box.get_current_user": {
		Method: "GET",
		Path:   "/users/me",
	},
	"box.get_file": {
		Method:   "GET",
		Path:     "/files/{fileId}",
		PathKeys: []string{"fileId"},
	},
	"box.get_folder": {
		Method:   "GET",
		Path:     "/folders/{folderId}",
		PathKeys: []string{"folderId"},
	},
	"box.list_folder_items": {
		Method:   "GET",
		Path:     "/folders/{folderId}/items",
		PathKeys: []string{"folderId"},
		Query:    []string{"useMarker", "marker", "offset", "limit", "sort", "direction"},
	},
	"box.list_folder_items_continue": {
		Method:   "GET",
		Path:     "/folders/{folderId}/items",
		PathKeys: []string{"folderId"},
		Query:    []string{"marker", "limit"},
		FixedQuery: map[string]string{
			"usemarker": "true",
		},
	},
	"box.search": {
		Method: "GET",
		Path:   "/search",
		Query:  []string{"query", "type", "limit", "offset", "sort", "direction"},
		QueryMap: map[string]string{
			"ancestor_folder_ids": "ancestorFolderIds",
			"content_types":       "contentTypes",
			"file_extensions":     "fileExtensions",
		},
	},
	"box.update_file": {
		Method:   "PUT",
		Path:     "/files/{fileId}",
		PathKeys: []string{"fileId"},
	},
	"box.update_folder": {
		Method:   "PUT",
		Path:     "/folders/{folderId}",
		PathKeys: []string{"folderId"},
	},
	"box.upload_file": {
		Method: "POST",
		Path:   "/files/content",
	},
}

type BoxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBoxExecutor() *BoxExecutor {
	return &BoxExecutor{client: http.DefaultClient, baseURL: boxAPIBaseURL}
}

func (e *BoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := boxRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Box")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range boxRequiredFields[req.ActionID] {
		if err := boxRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := boxRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := boxPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := boxPathValue(input, key)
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

	target := strings.TrimRight(func() string {
		if req.ActionID == "box.upload_file" {
			return "https://upload.box.com/api/2.0"
		}
		return e.baseURL
	}(), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := boxBodyForAction(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if etag := providers.ProviderOptionalString(input, "etag"); etag != "" {
		headers["if-match"] = etag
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
		return nil, providers.ProviderRedactError(boxStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Box"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Box"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func boxBuildBody(input map[string]any, route BoxRoute, secret string) (any, error) {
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

func boxRequireField(input map[string]any, name string) error {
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

func boxPathValue(input map[string]any, name string) (string, error) {
	if err := boxRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func boxStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func boxBodyForAction(action string, input map[string]any) (any, error) {
	payload := map[string]any{}
	switch action {
	case "box.create_folder":
		payload["name"] = input["name"]
		payload["parent"] = map[string]any{"id": input["parentFolderId"]}
	case "box.upload_file":
		payload["attributes"] = map[string]any{
			"name":   input["name"],
			"parent": map[string]any{"id": input["parentFolderId"]},
		}
		if v := providers.ProviderOptionalString(input, "contentCreatedAt"); v != "" {
			payload["content_created_at"] = v
		}
		if v := providers.ProviderOptionalString(input, "contentModifiedAt"); v != "" {
			payload["content_modified_at"] = v
		}
		payload["file"] = input["file"]
	case "box.update_file", "box.update_folder":
		for _, key := range []string{"name", "description"} {
			if v, ok := input[key]; ok && v != nil {
				payload[key] = v
			}
		}
		if v := providers.ProviderOptionalString(input, "parentFolderId"); v != "" {
			payload["parent"] = map[string]any{"id": v}
		}
	default:
		return nil, nil
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}
