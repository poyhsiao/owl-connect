package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	workiomAPIBaseURL     = "https://api.workiom.com"
	workiomAPIPathPrefix  = "/api/services/app"
)

type workiomExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWorkiomExecutor() *workiomExecutor {
	return &workiomExecutor{client: http.DefaultClient, baseURL: workiomAPIBaseURL}
}

func (e *workiomExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Workiom", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method, path string
	var query url.Values
	var body any
	switch req.ActionID {
	case "workiom.list_apps":
		method, path = http.MethodGet, "/Apps/GetAll"
	case "workiom.list_lists":
		appID, err := providers.ProviderInputString(input, "appId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/Lists/GetAll"
		query = url.Values{"appId": {appID}}
	case "workiom.get_list_metadata":
		listID, err := providers.ProviderInputString(input, "listId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/Lists/Get"
		query = url.Values{"id": {listID}}
		if expand, ok, err := providers.ProviderOptionalStrings(input, "expand"); err != nil {
			return nil, err
		} else if ok {
			query.Set("expand", strings.Join(expand, ","))
		}
	case "workiom.list_records":
		listID, err := providers.ProviderInputString(input, "listId")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"listId": listID}
		for _, key := range []string{"filters", "sorting", "skipCount", "maxResultCount"} {
			if value, ok := input[key]; ok && value != nil {
				payload[key] = value
			}
		}
		method, path, body = http.MethodPost, "/Data/All", payload
	case "workiom.create_record":
		listID, err := providers.ProviderInputString(input, "listId")
		if err != nil {
			return nil, err
		}
		record, ok := input["record"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "record must be an object.")
		}
		method, path = http.MethodPost, "/Data/Create"
		query = url.Values{"listId": {listID}}
		body = record
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/")+workiomAPIPathPrefix, path, query),
		Body:    body,
		Headers: providers.ProviderRequestHeaders(auth, nil),
	}, "Workiom", secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Workiom returned an invalid payload.")
	}
	if record["success"] == false || record["unAuthorizedRequest"] == true {
		return nil, providers.ProviderError("Workiom", secret, http.StatusBadGateway, payload)
	}
	return workiomTransform(req.ActionID, record), nil
}

func workiomNested(record map[string]any, path ...string) any {
	var current any = record
	for _, key := range path {
		object, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = object[key]
	}
	return current
}

func workiomArray(record map[string]any, paths ...[]string) []any {
	for _, path := range paths {
		if value := workiomNested(record, path...); value != nil {
			if items, ok := value.([]any); ok {
				return items
			}
		}
	}
	return nil
}

func workiomTransform(action string, record map[string]any) map[string]any {
	switch action {
	case "workiom.list_apps":
		items := workiomArray(record, []string{"items"}, []string{"result", "items"}, []string{"result"})
		return map[string]any{"apps": items, "raw": record}
	case "workiom.list_lists":
		items := workiomArray(record,
			[]string{"lists"}, []string{"items"}, []string{"result", "lists"},
			[]string{"result", "items"}, []string{"result"})
		return map[string]any{
			"lists": items,
			"totalCount": providers.ProviderNullableNumber(
				firstValue(record, []string{"totalCount"}, []string{"total_count"}, []string{"result", "totalCount"})),
			"raw": record,
		}
	case "workiom.get_list_metadata":
		return map[string]any{"list": providers.ProviderNullableObject(record["result"]), "raw": record}
	case "workiom.list_records":
		items := workiomArray(record, []string{"items"}, []string{"result", "items"})
		return map[string]any{
			"records": items,
			"totalCount": providers.ProviderNullableNumber(
				firstValue(record, []string{"totalCount"}, []string{"result", "totalCount"})),
			"summary": providers.ProviderNullableObject(
				firstValue(record, []string{"summary"}, []string{"result", "summary"})),
			"raw": record,
		}
	case "workiom.create_record":
		return map[string]any{"record": providers.ProviderNullableObject(record["result"]), "raw": record}
	}
	return map[string]any{"raw": record}
}

func firstValue(record map[string]any, paths ...[]string) any {
	for _, path := range paths {
		if value := workiomNested(record, path...); value != nil {
			return value
		}
	}
	return nil
}
