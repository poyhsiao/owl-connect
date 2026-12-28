package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zixflowAPIBaseURL = "https://api.zixflow.com/api/v1"

type ZixflowRoute struct {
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

var zixflowRequiredFields = map[string][]string{
	"zixflow.create_collection_record": nil,
	"zixflow.create_list_entry":        nil,
	"zixflow.delete_collection_record": nil,
	"zixflow.delete_list_entry":        nil,
	"zixflow.get_collection":           nil,
	"zixflow.get_collection_record":    nil,
	"zixflow.get_list":                 nil,
	"zixflow.get_list_entry":           nil,
	"zixflow.get_workspace_member":     nil,
	"zixflow.list_collections":         nil,
	"zixflow.list_lists":               nil,
	"zixflow.list_workspace_members":   nil,
	"zixflow.query_collection_records": []string{"collectionId", "limit", "offset"},
	"zixflow.query_list_entries":       []string{"listId", "limit", "offset"},
	"zixflow.update_collection_record": nil,
	"zixflow.update_list_entry":        nil,
}

var zixflowRoutes = map[string]ZixflowRoute{
	"zixflow.create_collection_record": {
		Method: "POST",
		Path:   "/collection-records/{collectionId}",
		PathMap: map[string]string{
			"collectionId": "collectionId",
		},
		BodyObject: "record",
	},
	"zixflow.create_list_entry": {
		Method: "POST",
		Path:   "/list-entries/{listId}",
		PathMap: map[string]string{
			"listId": "listId",
		},
		BodyObject: "entry",
	},
	"zixflow.delete_collection_record": {
		Method: "DELETE",
		Path:   "/collection-records/{collectionId}/{recordId}",
		PathMap: map[string]string{
			"collectionId": "collectionId",
			"recordId":     "recordId",
		},
	},
	"zixflow.delete_list_entry": {
		Method: "DELETE",
		Path:   "/list-entries/{listId}/{entryId}",
		PathMap: map[string]string{
			"entryId": "entryId",
			"listId":  "listId",
		},
	},
	"zixflow.get_collection": {
		Method: "GET",
		Path:   "/collections/{collectionId}",
		PathMap: map[string]string{
			"collectionId": "collectionId",
		},
	},
	"zixflow.get_collection_record": {
		Method: "GET",
		Path:   "/collection-records/{collectionId}/{recordId}",
		PathMap: map[string]string{
			"collectionId": "collectionId",
			"recordId":     "recordId",
		},
	},
	"zixflow.get_list": {
		Method: "GET",
		Path:   "/lists/{listId}",
		PathMap: map[string]string{
			"listId": "listId",
		},
	},
	"zixflow.get_list_entry": {
		Method: "GET",
		Path:   "/list-entries/{listId}/{entryId}",
		PathMap: map[string]string{
			"entryId": "entryId",
			"listId":  "listId",
		},
	},
	"zixflow.get_workspace_member": {
		Method: "GET",
		Path:   "/workspace-members/{memberId}",
		PathMap: map[string]string{
			"memberId": "memberId",
		},
	},
	"zixflow.list_collections": {
		Method: "GET",
		Path:   "/collections",
	},
	"zixflow.list_lists": {
		Method: "GET",
		Path:   "/lists",
	},
	"zixflow.list_workspace_members": {
		Method: "GET",
		Path:   "/workspace-members",
	},
	"zixflow.query_collection_records": {
		Method: "POST",
		Path:   "/collection-records/{collectionId}/query",
		PathMap: map[string]string{
			"collectionId": "collectionId",
		},
		Body: []string{"filter", "sort", "limit", "offset"},
	},
	"zixflow.query_list_entries": {
		Method: "POST",
		Path:   "/list-entries/{listId}/query",
		PathMap: map[string]string{
			"listId": "listId",
		},
		Body: []string{"filter", "sort", "limit", "offset"},
	},
	"zixflow.update_collection_record": {
		Method: "PATCH",
		Path:   "/collection-records/{collectionId}/{recordId}",
		PathMap: map[string]string{
			"collectionId": "collectionId",
			"recordId":     "recordId",
		},
		BodyObject: "record",
	},
	"zixflow.update_list_entry": {
		Method: "PATCH",
		Path:   "/list-entries/{listId}/{entryId}",
		PathMap: map[string]string{
			"entryId": "entryId",
			"listId":  "listId",
		},
		BodyObject: "entry",
	},
}

type ZixflowExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZixflowExecutor() *ZixflowExecutor {
	return &ZixflowExecutor{client: http.DefaultClient, baseURL: zixflowAPIBaseURL}
}

func (e *ZixflowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zixflowRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Zixflow", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zixflowRequiredFields[req.ActionID] {
		if err := zixflowRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zixflowRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zixflowPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zixflowPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "Authorization": "Bearer " + secret}
	headers["accept"] = "application/json"

	body, err := zixflowBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(zixflowStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Zixflow"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Zixflow"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Zixflow returned invalid JSON."), secret)
	}
	succeeded := true
	if value, ok := record["status"].(bool); ok {
		succeeded = value
	}
	if !succeeded {
		message := "Zixflow request failed."
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			message = text
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
	}
	message := "success"
	if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
		message = text
	}
	result := map[string]any{"status": succeeded, "message": message}
	if outputKey, ok := zixflowOutputKeys[req.ActionID]; ok {
		if data, ok := record["data"]; ok {
			result[outputKey] = data
		}
	}
	switch req.ActionID {
	case "zixflow.create_collection_record":
		result["recordId"] = providers.ProviderStringValue(record["_id"])
		result["record"] = record["data"]
	case "zixflow.create_list_entry":
		result["entryId"] = providers.ProviderStringValue(record["_id"])
		result["entry"] = record["data"]
	}
	payload = result

	return payload, nil
}

func zixflowBuildBody(input map[string]any, route ZixflowRoute, secret string) (any, error) {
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

func zixflowRequireField(input map[string]any, name string) error {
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

func zixflowPathValue(input map[string]any, name string) (string, error) {
	if err := zixflowRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zixflowStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

var zixflowOutputKeys = map[string]string{
	"zixflow.list_collections":         "collections",
	"zixflow.get_collection":           "collection",
	"zixflow.query_collection_records": "records",
	"zixflow.get_collection_record":    "record",
	"zixflow.list_lists":               "lists",
	"zixflow.get_list":                 "list",
	"zixflow.query_list_entries":       "entries",
	"zixflow.get_list_entry":           "entry",
	"zixflow.list_workspace_members":   "members",
	"zixflow.get_workspace_member":     "member",
}
