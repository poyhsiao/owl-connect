package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const (
	statsigAPIBaseURL = "https://statsigapi.net"
	statsigAPIVersion = "20240601"
)

type statsigExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStatsigExecutor() *statsigExecutor {
	return &statsigExecutor{client: http.DefaultClient, baseURL: statsigAPIBaseURL}
}

func (e *statsigExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Statsig", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, query, list := "", url.Values{}, false
	switch req.ActionID {
	case "statsig.get_project":
		path = "/console/v1/project"
	case "statsig.list_gates":
		path, list = "/console/v1/gates", true
		statsigSetQuery(query, input, map[string]string{
			"type": "type", "typeReason": "typeReason", "releasePipelineID": "releasePipelineID",
			"teamID": "teamID", "targetAppID": "targetAppID", "creatorName": "creatorName", "creatorID": "creatorID",
		})
		for inputKey, queryKey := range map[string]string{"idTypes": "idType", "passRates": "passRate", "rolloutRates": "rolloutRate", "tags": "tags"} {
			statsigAppendList(query, input, inputKey, queryKey)
		}
		for _, field := range []string{"includeArchived", "includeArchiveMetadata", "store0100Exposures"} {
			statsigSetBool(query, input, field)
		}
		statsigSetPaging(query, input)
	case "statsig.get_gate":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/console/v1/gates/" + url.PathEscape(id)
		statsigSetBool(query, input, "includeArchiveMetadata")
	case "statsig.list_dynamic_configs":
		path, list = "/console/v1/dynamic_configs", true
		statsigSetQuery(query, input, map[string]string{
			"releasePipelineID": "releasePipelineID", "teamID": "teamID", "targetAppID": "targetAppID",
			"type": "type", "typeReason": "typeReason", "creatorName": "creatorName", "creatorID": "creatorID",
		})
		statsigAppendList(query, input, "tags", "tags")
		statsigSetPaging(query, input)
	case "statsig.get_dynamic_config":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/console/v1/dynamic_configs/" + url.PathEscape(id)
	case "statsig.list_segments":
		path, list = "/console/v1/segments", true
		statsigSetPaging(query, input)
	case "statsig.get_segment":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/console/v1/segments/" + url.PathEscape(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint,
		Headers: map[string]string{
			"statsig-api-key": apiKey, "statsig-api-version": statsigAPIVersion, "accept": "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = "Statsig request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	payload, err := providers.ProviderJSONObject(raw, "Statsig response")
	if err != nil {
		return nil, err
	}
	message, _ := payload["message"].(string)
	out := map[string]any{"message": message, "raw": payload}
	if list {
		data, _ := payload["data"].([]any)
		if data == nil {
			data = []any{}
		}
		pagination := payload["pagination"]
		if pagination == nil {
			pagination = map[string]any{}
		}
		out["data"], out["pagination"] = data, pagination
	} else {
		data := payload["data"]
		if data == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Statsig response is missing data.")
		}
		out["data"] = data
	}
	return out, nil
}

func statsigSetQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func statsigSetBool(query url.Values, input map[string]any, field string) {
	if value, ok, err := providers.ProviderOptionalBool(input, field); err == nil && ok {
		query.Set(field, strconv.FormatBool(value))
	}
}

func statsigSetPaging(query url.Values, input map[string]any) {
	for _, field := range []string{"limit", "page"} {
		if value, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok {
			query.Set(field, strconv.Itoa(value))
		}
	}
}

func statsigAppendList(query url.Values, input map[string]any, inputKey, queryKey string) {
	items, ok, err := providers.ProviderOptionalList(input, inputKey)
	if err != nil || !ok {
		return
	}
	for _, item := range items {
		if text := providers.ProviderStringValue(item); text != "" {
			query.Add(queryKey, text)
		}
	}
}
