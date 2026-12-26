package productivity

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const dialpadWfmBaseURL = "https://api.teamsurfboard.com/api/v1"

type dialpadWfmExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDialpadWfmExecutor() *dialpadWfmExecutor {
	return &dialpadWfmExecutor{}
}

func (e *dialpadWfmExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path, itemKey string
	var optional []string
	switch req.ActionID {
	case "dialpad_wfm.get_schedule":
		path, itemKey, optional = "/schedule", "data", []string{"include_deleted_agents", "page[size]", "page[after]"}
	case "dialpad_wfm.list_agent_metrics":
		path, itemKey, optional = "/metrics/agent", "items", []string{"emails", "include_deleted_agents", "limit", "cursor"}
	case "dialpad_wfm.list_activity_metrics":
		path, itemKey, optional = "/metrics/activity", "items", []string{"emails", "include_deleted_agents", "limit", "cursor"}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dialpad WFM", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	query, err := dialpadWfmQuery(req.Input, optional...)
	if err != nil {
		return nil, err
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = dialpadWfmBaseURL
	}
	payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(base, path, query),
		Headers: providers.ProviderRequestHeaders(auth, nil),
	}, "Dialpad WFM", secret)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dialpad WFM returned an invalid response.")
	}

	switch req.ActionID {
	case "dialpad_wfm.get_schedule":
		items, ok := record["data"].([]any)
		if !ok || record["links"] == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Dialpad WFM schedule data is invalid.")
		}
		return map[string]any{"data": items, "links": record["links"]}, nil
	default:
		items, ok := record[itemKey].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Dialpad WFM metrics items are invalid.")
		}
		return map[string]any{"items": items, "cursor": providers.ProviderNullableString(record["cursor"])}, nil
	}
}

func dialpadWfmQuery(input map[string]any, optional ...string) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"start", "end"} {
		value, err := providers.ProviderInputString(input, name)
		if err != nil {
			return nil, err
		}
		query.Set(name, value)
	}
	for _, spec := range optional {
		inputName := spec
		switch spec {
		case "include_deleted_agents":
			inputName = "includeDeletedAgents"
		case "page[size]":
			inputName = "pageSize"
		case "page[after]":
			inputName = "pageAfter"
		}
		switch value := input[inputName].(type) {
		case string:
			if value != "" {
				query.Set(spec, value)
			}
		case float64:
			query.Set(spec, providers.ProviderStringValue(value))
		case int:
			query.Set(spec, providers.ProviderStringValue(float64(value)))
		case bool:
			query.Set(spec, "true")
		}
	}

	return query, nil
}

func NewDialpadWfmProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Dialpad WFM", dialpadWfmBaseURL, func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	})
}
