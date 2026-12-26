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

const quintadbAPIBaseURL = "https://quintadb.com"

type quintadbExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQuintadbExecutor() *quintadbExecutor {
	return &quintadbExecutor{client: http.DefaultClient, baseURL: quintadbAPIBaseURL}
}

type quintadbRoute struct {
	method      string
	path        string
	required    []string
	query       []string
	resultKey   string
	resultArray bool
	body        func(input map[string]any) any
}

var quintadbRoutes = map[string]quintadbRoute{
	"quintadb.list_databases": {path: "/apps.json", query: []string{"page"}, resultKey: "databases", resultArray: true},
	"quintadb.get_database":   {path: "/apps/{databaseId}.json", required: []string{"databaseId"}, resultKey: "database"},
	"quintadb.list_forms":     {path: "/apps/{databaseId}/entities.json", required: []string{"databaseId"}, resultKey: "forms", resultArray: true},
	"quintadb.list_fields":    {path: "/apps/{databaseId}/entities/{formId}/properties.json", required: []string{"databaseId", "formId"}, resultKey: "fields", resultArray: true},
	"quintadb.list_records":   {path: "/apps/{databaseId}/dtypes/entity/{formId}.json", required: []string{"databaseId", "formId"}, query: []string{"page", "perPage", "viewId", "nameValue"}, resultKey: "records", resultArray: true},
	"quintadb.get_record":     {path: "/apps/{databaseId}/dtypes/{recordId}.json", required: []string{"databaseId", "recordId"}, query: []string{"nameValue"}, resultKey: "record"},
	"quintadb.create_record":  {method: http.MethodPost, path: "/apps/{databaseId}/dtypes.json", required: []string{"databaseId", "formId", "values"}, resultKey: "record", body: quintadbCreateBody},
	"quintadb.update_record":  {method: http.MethodPut, path: "/apps/{databaseId}/dtypes/{recordId}.json", required: []string{"databaseId", "recordId", "values"}, resultKey: "record", body: quintadbUpdateBody},
	"quintadb.delete_record":  {method: http.MethodDelete, path: "/apps/{databaseId}/dtypes/{recordId}.json", required: []string{"databaseId", "recordId"}, resultKey: "record"},
}

func (e *quintadbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := quintadbRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "QuintaDB", providers.APIKeyQuery("rest_api_key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if name == "values" {
			values, ok := input["values"].(map[string]any)
			if !ok || len(values) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "values must be an object.")
			}
			continue
		}
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	for _, key := range []string{"databaseId", "formId", "recordId"} {
		placeholder := "{" + key + "}"
		if !strings.Contains(path, placeholder) {
			continue
		}
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, placeholder, providers.JSEncode(value))
	}
	query := url.Values{}
	query.Set("rest_api_key", auth.QueryValue)
	for _, key := range route.query {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		switch key {
		case "nameValue":
			if flag, _, err := providers.ProviderOptionalBool(input, "nameValue"); err != nil {
				return nil, err
			} else if flag {
				query.Set("name_value", "1")
			}
		case "perPage":
			query.Set("per_page", providers.ProviderStringValue(value))
		case "viewId":
			query.Set("view", providers.ProviderStringValue(value))
		default:
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: route.method, URL: target}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.body != nil {
		call.Body = route.body(input)
		call.Headers = map[string]string{"content-type": "application/json"}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := ""
		if parseErr == nil {
			message = providers.ProviderErrorMessage(payload)
			if message == "" {
				if text, ok := payload.(string); ok {
					message = strings.TrimSpace(text)
				}
			}
		} else {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(quintadbStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "QuintaDB returned invalid JSON.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "QuintaDB returned an invalid response object.")
	}
	if route.resultArray {
		items, ok := record[route.resultKey].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "QuintaDB response is missing the %s array.", route.resultKey)
		}
		return map[string]any{route.resultKey: items}, nil
	}
	object, ok := record[route.resultKey].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "QuintaDB response is missing the %s object.", route.resultKey)
	}
	return map[string]any{route.resultKey: object}, nil
}

func quintadbCreateBody(input map[string]any) any {
	values := map[string]any{}
	for key, value := range input["values"].(map[string]any) {
		values[key] = value
	}
	values["entity_id"] = input["formId"]
	return map[string]any{"values": values}
}

func quintadbUpdateBody(input map[string]any) any {
	return map[string]any{"values": input["values"]}
}

func quintadbStatusError(status int, message string) error {
	if message == "" {
		message = "QuintaDB request failed with HTTP " + strconv.Itoa(status) + "."
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
