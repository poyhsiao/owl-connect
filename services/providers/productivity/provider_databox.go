package productivity

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const databoxAPIBaseURL = "https://api.databox.com"

type databoxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDataboxExecutor() *databoxExecutor {
	return &databoxExecutor{client: http.DefaultClient, baseURL: databoxAPIBaseURL}
}

var databoxActionNames = map[string]bool{
	"databox.list_accounts":                true,
	"databox.create_data_source":           true,
	"databox.delete_data_source":           true,
	"databox.create_dataset":               true,
	"databox.delete_dataset":               true,
	"databox.push_dataset_data":            true,
	"databox.get_dataset_ingestion_status": true,
}

func (e *databoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !databoxActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Databox", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body map[string]any
	switch req.ActionID {
	case "databox.list_accounts":
		method, path = http.MethodGet, "/v1/accounts"
	case "databox.create_data_source":
		accountID, err := providers.ProviderRequiredInt(req.Input, "accountId")
		if err != nil {
			return nil, err
		}
		title, err := providers.ProviderInputString(req.Input, "title")
		if err != nil {
			return nil, err
		}
		timezone, err := providers.ProviderInputString(req.Input, "timezone")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/data-sources"
		body = map[string]any{"accountId": accountID, "title": title, "timezone": timezone}
	case "databox.delete_data_source":
		id, err := providers.ProviderInputString(req.Input, "dataSourceId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/data-sources/"+providers.JSEncode(id)
	case "databox.create_dataset":
		dsID, err := providers.ProviderInputString(req.Input, "dataSourceId")
		if err != nil {
			return nil, err
		}
		title, err := providers.ProviderInputString(req.Input, "title")
		if err != nil {
			return nil, err
		}
		keys, ok := req.Input["primaryKeys"]
		if !ok || keys == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "primaryKeys is required.")
		}
		method, path = http.MethodPost, "/v1/datasets"
		body = map[string]any{"dataSourceId": dsID, "title": title, "primaryKeys": keys}
	case "databox.delete_dataset":
		id, err := providers.ProviderInputString(req.Input, "datasetId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/datasets/"+providers.JSEncode(id)
	case "databox.push_dataset_data":
		id, err := providers.ProviderInputString(req.Input, "datasetId")
		if err != nil {
			return nil, err
		}
		records, ok := req.Input["records"]
		if !ok || records == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "records is required.")
		}
		method, path = http.MethodPost, "/v1/datasets/"+providers.JSEncode(id)+"/data"
		body = map[string]any{"records": records}
	case "databox.get_dataset_ingestion_status":
		id, err := providers.ProviderInputString(req.Input, "datasetId")
		if err != nil {
			return nil, err
		}
		ingestionID, err := providers.ProviderInputString(req.Input, "ingestionId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/v1/datasets/"+providers.JSEncode(id)+"/ingestions/"+providers.JSEncode(ingestionID)
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	call := providers.ProviderCall{Method: method, URL: e.baseURL + path, Headers: headers}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := databoxErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	if req.ActionID == "databox.create_data_source" || req.ActionID == "databox.create_dataset" {
		record, _ := payload.(map[string]any)
		outputKey := "dataSource"
		if req.ActionID == "databox.create_dataset" {
			outputKey = "dataset"
		}
		if resource, ok := record[outputKey]; ok {
			return map[string]any{"requestId": record["requestId"], outputKey: resource}, nil
		}
		requestID, _ := record["requestId"].(string)
		delete(record, "requestId")
		return map[string]any{"requestId": requestID, outputKey: record}, nil
	}

	return payload, nil
}

func databoxErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if value, ok := nested["message"].(string); ok {
			return value
		}
	}

	return ""
}
