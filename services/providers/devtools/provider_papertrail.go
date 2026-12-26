package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const papertrailAPIBaseURL = "https://papertrailapp.com/api/v1"

type papertrailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPapertrailExecutor() *papertrailExecutor {
	return &papertrailExecutor{client: http.DefaultClient, baseURL: papertrailAPIBaseURL}
}

func (e *papertrailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Papertrail", providers.APIKeyHeader("x-papertrail-token", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "papertrail.search_events":
		path = "/events/search.json"
		for _, key := range []string{"q", "system_id", "group_id", "min_id", "min_time", "max_id", "max_time", "limit", "tail"} {
			source := key
			if key == "q" {
				if value, present := input["query"]; present && value != nil {
					query.Set("q", providers.ProviderStringValue(value))
					continue
				}
			}
			if value, present := input[source]; present && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	case "papertrail.list_systems":
		path = "/systems.json"
	case "papertrail.list_groups":
		path = "/groups.json"
	case "papertrail.list_saved_searches":
		path = "/searches.json"
	case "papertrail.create_saved_search":
		method = http.MethodPost
		path = "/searches.json"
		body = map[string]any{"search": papertrailSearchBody(input)}
	case "papertrail.update_saved_search", "papertrail.delete_saved_search":
		id, err := providers.ProviderRequiredInt(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/searches/" + strconv.Itoa(id) + ".json"
		if req.ActionID == "papertrail.update_saved_search" {
			method = http.MethodPut
			body = map[string]any{"search": papertrailSearchBody(input)}
		} else {
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if req.ActionID == "papertrail.create_saved_search" || req.ActionID == "papertrail.update_saved_search" {
		if err := papertrailValidateSearch(input); err != nil {
			return nil, err
		}
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(papertrailStatusError(status, payload), secret)
	}
	switch req.ActionID {
	case "papertrail.search_events":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Papertrail returned an invalid event search response."), secret)
		}
		events, _ := record["events"].([]any)
		if events == nil {
			events = []any{}
		}
		return map[string]any{
			"events":    events,
			"minId":     providers.ProviderNullableString(record["min_id"]),
			"maxId":     providers.ProviderNullableString(record["max_id"]),
			"minTimeAt": providers.ProviderNullableString(record["min_time_at"]),
			"maxTimeAt": providers.ProviderNullableString(record["max_time_at"]),
		}, nil
	case "papertrail.list_systems":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Papertrail returned an invalid systems response."), secret)
		}
		return map[string]any{"systems": items}, nil
	case "papertrail.list_groups":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Papertrail returned an invalid groups response."), secret)
		}
		return map[string]any{"groups": items}, nil
	case "papertrail.list_saved_searches":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Papertrail returned an invalid searches response."), secret)
		}
		return map[string]any{"savedSearches": items}, nil
	case "papertrail.delete_saved_search":
		record, _ := payload.(map[string]any)
		message := "Saved search deleted"
		if record != nil && providers.ProviderOptionalString(record, "message") != "" {
			message = providers.ProviderOptionalString(record, "message")
		}
		return map[string]any{"message": message}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Papertrail returned an invalid saved search response."), secret)
	}

	return map[string]any{"savedSearch": record}, nil
}

func papertrailValidateSearch(input map[string]any) error {
	if _, err := providers.ProviderInputString(input, "name"); err != nil {
		return err
	}
	_, err := providers.ProviderInputString(input, "query")

	return err
}

func papertrailSearchBody(input map[string]any) map[string]any {
	body := map[string]any{
		"name":  input["name"],
		"query": input["query"],
	}
	if value, present := input["groupId"]; present && value != nil {
		body["group_id"] = value
	}

	return body
}

func papertrailStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
