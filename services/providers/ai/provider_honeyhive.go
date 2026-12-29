package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const honeyhiveDefaultBaseURL = "https://api.honeyhive.ai"

type honeyhiveExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHoneyhiveExecutor() *honeyhiveExecutor {
	return &honeyhiveExecutor{client: http.DefaultClient, baseURL: honeyhiveDefaultBaseURL}
}

func (e *honeyhiveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "HoneyHive", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "honeyhive.")
	method := http.MethodGet
	path := "/v1/datasets"
	query := url.Values{}
	var body any

	switch action {
	case "list_datasets":
		providers.SetQueryString(query, "dataset_id", providers.ProviderOptionalString(req.Input, "datasetId"))
		providers.SetQueryString(query, "name", providers.ProviderOptionalString(req.Input, "name"))
	case "create_dataset":
		method = http.MethodPost
		body, err = honeyhiveDatasetBody(req.Input)
		if err != nil {
			return nil, err
		}
	case "update_dataset":
		method = http.MethodPut
		id, err := providers.ProviderInputString(req.Input, "datasetId")
		if err != nil {
			return nil, err
		}
		path = "/v1/datasets/" + providers.JSEncode(id)
		body, err = honeyhiveDatasetBody(req.Input)
		if err != nil {
			return nil, err
		}
	case "delete_dataset":
		method = http.MethodDelete
		id, err := providers.ProviderInputString(req.Input, "datasetId")
		if err != nil {
			return nil, err
		}
		path = "/v1/datasets/" + providers.JSEncode(id)
	case "add_datapoints":
		method = http.MethodPost
		id, err := providers.ProviderInputString(req.Input, "datasetId")
		if err != nil {
			return nil, err
		}
		mapping, err := providers.RequiredObject(req.Input, "mapping")
		if err != nil {
			return nil, err
		}
		path = "/v1/datasets/" + providers.JSEncode(id) + "/datapoints"
		mapped := map[string]any{}
		for inputKey, targetKey := range map[string]string{"inputs": "inputs", "history": "history", "groundTruth": "ground_truth"} {
			items, ok, err := providers.OptionalStringSlice(mapping, inputKey)
			if err != nil {
				return nil, err
			}
			if ok {
				mapped[targetKey] = items
			}
		}
		body = map[string]any{"data": req.Input["data"], "mapping": mapped}
	case "remove_datapoint":
		method = http.MethodDelete
		id, err := providers.ProviderInputString(req.Input, "datasetId")
		if err != nil {
			return nil, err
		}
		dpID, err := providers.ProviderInputString(req.Input, "datapointId")
		if err != nil {
			return nil, err
		}
		path = "/v1/datasets/" + providers.JSEncode(id) + "/datapoints/" + providers.JSEncode(dpID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "HoneyHive", auth, secret, providers.ProviderCall{
		Method: method, URL: target, Body: body,
	})
	if err != nil {
		return nil, err
	}
	return honeyhiveNormalize(action, payload)
}

func honeyhiveDatasetBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	for _, key := range []string{"name", "description"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			body[key] = value
		}
	}
	items, ok, err := providers.OptionalStringSlice(input, "datapoints")
	if err != nil {
		return nil, err
	}
	if ok {
		body["datapoints"] = items
	}

	return body, nil
}

func honeyhiveObject(value any, label string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HoneyHive returned an invalid %s.", label)
	}

	return object, nil
}

func honeyhiveNormalize(action string, payload any) (any, error) {
	object, err := honeyhiveObject(payload, "response")
	if err != nil {
		return nil, err
	}
	switch action {
	case "list_datasets":
		items, ok := object["datasets"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HoneyHive response missing datasets array.")
		}
		return map[string]any{"datasets": items}, nil
	case "create_dataset":
		inserted, _ := object["inserted"].(bool)
		result, err := honeyhiveObject(object["result"], "create_dataset.result")
		if err != nil {
			return nil, err
		}
		id, ok := result["insertedId"].(string)
		if !ok || id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HoneyHive create_dataset.result missing insertedId.")
		}
		return map[string]any{"inserted": inserted, "result": map[string]any{"insertedId": id}}, nil
	case "update_dataset":
		result, err := honeyhiveObject(object["result"], "update_dataset.result")
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": result}, nil
	case "delete_dataset":
		result, err := honeyhiveObject(object["result"], "delete_dataset.result")
		if err != nil {
			return nil, err
		}
		id, ok := result["id"].(string)
		if !ok || id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HoneyHive delete_dataset.result missing id.")
		}
		return map[string]any{"result": map[string]any{"id": id}}, nil
	case "add_datapoints":
		inserted, _ := object["inserted"].(bool)
		ids, ok := object["datapoint_ids"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HoneyHive response missing datapoint_ids array.")
		}
		return map[string]any{"inserted": inserted, "datapoint_ids": ids}, nil
	default:
		dereferenced, _ := object["dereferenced"].(bool)
		message, _ := object["message"].(string)
		return map[string]any{"dereferenced": dereferenced, "message": message}, nil
	}
}
