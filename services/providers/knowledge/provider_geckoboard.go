package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// geckoboardBaseURL is the Geckoboard Datasets API root.
const geckoboardBaseURL = "https://api.geckoboard.com"

// GeckoboardExecutor implements the Geckoboard Datasets API actions.
type GeckoboardExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewGeckoboardExecutor() *GeckoboardExecutor {
	return &GeckoboardExecutor{Client: http.DefaultClient, BaseURL: geckoboardBaseURL}
}

func (e *GeckoboardExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return geckoboardBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *GeckoboardExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *GeckoboardExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "geckoboard.find_or_create_dataset",
		"geckoboard.append_dataset_data",
		"geckoboard.replace_dataset_data",
		"geckoboard.delete_dataset":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Geckoboard", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	datasetID, err := providers.ProviderInputString(req.Input, "datasetId")
	if err != nil {
		return nil, err
	}
	path := "/datasets/" + url.PathEscape(datasetID)
	method := http.MethodPut
	var body any
	switch req.ActionID {
	case "geckoboard.find_or_create_dataset":
		fields, ok := req.Input["fields"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an object.")
		}
		request := map[string]any{"fields": fields}
		if uniqueBy, ok := req.Input["uniqueBy"].([]any); ok {
			request["unique_by"] = uniqueBy
		}
		body = request
	case "geckoboard.append_dataset_data":
		records, err := geckoboardRecords(req.Input)
		if err != nil {
			return nil, err
		}
		request := map[string]any{"data": records}
		if deleteBy := providers.ProviderOptionalString(req.Input, "deleteBy"); deleteBy != "" {
			request["delete_by"] = deleteBy
		}
		method, path, body = http.MethodPost, path+"/data", request
	case "geckoboard.replace_dataset_data":
		records, err := geckoboardRecords(req.Input)
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPut, path+"/data", map[string]any{"data": records}
	case "geckoboard.delete_dataset":
		method = http.MethodDelete
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method,
		URL:    e.baseURL() + path,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, geckoboardErrorMessage(raw))
	}

	payload, err := providers.ProviderJSONObject(raw, "Geckoboard")
	if err != nil {
		return nil, err
	}
	if req.ActionID != "geckoboard.find_or_create_dataset" {
		return payload, nil
	}

	dataset, err := geckoboardDataset(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"dataset": dataset}, nil
}

func geckoboardRecords(input map[string]any) ([]any, error) {
	records, ok := input["records"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "records must be an array.")
	}

	return records, nil
}

func geckoboardDataset(payload map[string]any) (map[string]any, error) {
	id, ok := payload["id"].(string)
	if !ok || strings.TrimSpace(id) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Geckoboard response is missing id.")
	}
	fields, ok := payload["fields"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Geckoboard response is missing fields.")
	}

	var uniqueBy any
	if list, ok := payload["unique_by"].([]any); ok {
		names := make([]string, 0, len(list))
		for _, item := range list {
			if name, ok := item.(string); ok {
				names = append(names, strings.TrimSpace(name))
			}
		}
		uniqueBy = names
	}

	return map[string]any{
		"id":        id,
		"fields":    fields,
		"unique_by": uniqueBy,
		"raw":       payload,
	}, nil
}

func geckoboardErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "error_message"} {
		if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, field := range []string{"message", "detail"} {
				if message, ok := first[field].(string); ok && strings.TrimSpace(message) != "" {
					return message
				}
			}
		}
	}

	return ""
}
