package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const retableBaseURL = "https://api.retable.io"

type retableExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRetableExecutor() *retableExecutor {
	return &retableExecutor{client: http.DefaultClient, baseURL: retableBaseURL}
}

type retableRoute struct {
	method   string
	path     string
	pathKey  string
	suffix   string
	required []string
}

var retableRoutes = map[string]retableRoute{
	"retable.list_workspaces": {path: "/v1/public/workspace"},
	"retable.list_projects":   {path: "/v1/public/workspace/", pathKey: "workspaceId", suffix: "/project"},
	"retable.list_retables":   {path: "/v1/public/project/", pathKey: "projectId", suffix: "/retable"},
	"retable.get_retable":     {path: "/v1/public/retable/", pathKey: "retableId"},
	"retable.list_rows":       {path: "/v1/public/retable/", pathKey: "retableId", suffix: "/data"},
	"retable.search_rows":     {path: "/v1/public/retable/", pathKey: "retableId", suffix: "/search", required: []string{"columnId", "term"}},
	"retable.insert_rows":     {method: http.MethodPost, path: "/v1/public/retable/", pathKey: "retableId", suffix: "/data"},
	"retable.update_rows":     {method: http.MethodPut, path: "/v1/public/retable/", pathKey: "retableId", suffix: "/data"},
	"retable.delete_rows":     {method: http.MethodDelete, path: "/v1/public/retable/", pathKey: "retableId", suffix: "/data"},
}

func (e *retableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := retableRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Retable", providers.APIKeyHeader("ApiKey", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, key := range route.required {
		if _, err := providers.ProviderInputString(input, key); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		id, err := providers.ProviderInputString(input, route.pathKey)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	path += route.suffix

	query := url.Values{}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     e.baseURL + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	switch req.ActionID {
	case "retable.list_rows":
		if ids := retableJoinInts(input["rowIds"]); ids != "" {
			query.Set("row_id", ids)
		}
	case "retable.search_rows":
		query.Set("columnID", providers.ProviderOptionalString(input, "columnId"))
		query.Set("term", providers.ProviderOptionalString(input, "term"))
		if ids := retableJoinStrings(input["columnIds"]); ids != "" {
			query.Set("columnIDs", ids)
		}
		if err := retableSetQueryNumber(query, input, "limit"); err != nil {
			return nil, err
		}
		if err := retableSetQueryNumber(query, input, "offset"); err != nil {
			return nil, err
		}
	case "retable.insert_rows":
		call.Body = map[string]any{"data": input["rows"]}
	case "retable.update_rows":
		call.Body = map[string]any{"rows": input["rows"]}
	case "retable.delete_rows":
		call.Body = map[string]any{"row_ids": retableInts(input["rowIds"])}
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(retableStatusError(status, payload), secret)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Retable response must be an object.")
	}
	data, ok := envelope["data"]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Retable response data is required.")
	}
	switch req.ActionID {
	case "retable.list_workspaces":
		record, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retable workspace response data is not an object.")
		}
		items, ok := record["workspaces"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retable workspaces must be an array.")
		}
		return map[string]any{"workspaces": items}, nil
	case "retable.list_projects":
		record, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retable project response data is not an object.")
		}
		items, ok := record["projects"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retable projects must be an array.")
		}
		return map[string]any{"projects": items}, nil
	case "retable.list_retables":
		record, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retable table response data is not an object.")
		}
		items, ok := record["retables"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retable retables must be an array.")
		}
		return map[string]any{"retables": items}, nil
	case "retable.get_retable":
		return map[string]any{"retable": data}, nil
	case "retable.list_rows", "retable.search_rows":
		record, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retable row response data is not an object.")
		}
		rows, ok := record["rows"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retable rows must be an array.")
		}
		return map[string]any{"rows": rows, "count": record["count"]}, nil
	case "retable.delete_rows":
		record, _ := data.(map[string]any)
		count, ok := providers.ProviderInteger(record["deleted_row_count"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Retable deleted_row_count must be an integer.")
		}
		return map[string]any{"deletedRowCount": count}, nil
	default:
		return map[string]any{"result": data}, nil
	}
}

func retableStatusError(status int, payload any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "Retable request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status >= 500 || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}

	return providers.ProviderStatusError(status, message)
}

func retableInts(value any) []int {
	items, ok := value.([]any)
	if !ok {
		return []int{}
	}
	out := make([]int, 0, len(items))
	for _, item := range items {
		if n, ok := providers.ProviderInteger(item); ok && n > 0 {
			out = append(out, n)
		}
	}

	return out
}

func retableJoinInts(value any) string {
	parts := retableInts(value)
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		texts = append(texts, strconv.Itoa(part))
	}

	return strings.Join(texts, ",")
}

func retableJoinStrings(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	texts := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			texts = append(texts, text)
		}
	}

	return strings.Join(texts, ",")
}

func retableSetQueryNumber(query url.Values, input map[string]any, key string) error {
	number, ok, err := providers.ProviderOptionalNumber(input, key)
	if err != nil {
		return err
	}
	if ok {
		query.Set(key, providers.ProviderStringValue(number))
	}

	return nil
}
