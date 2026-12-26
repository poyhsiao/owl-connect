package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const runpodAPIBaseURL = "https://rest.runpod.io/v1"

type runpodExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRunpodExecutor() *runpodExecutor {
	return &runpodExecutor{client: http.DefaultClient, baseURL: runpodAPIBaseURL}
}

var runpodActions = map[string]bool{
	"runpod.list_pods": true, "runpod.get_pod": true, "runpod.start_pod": true,
	"runpod.stop_pod": true, "runpod.restart_pod": true, "runpod.reset_pod": true,
	"runpod.delete_pod": true,
}

var runpodArrayKeys = map[string]bool{
	"cpuFlavorId": true, "dataCenterId": true, "gpuTypeId": true,
}
var runpodBoolKeys = map[string]bool{
	"includeMachine": true, "includeNetworkVolume": true, "includeSavingsPlans": true,
	"includeTemplate": true, "includeWorkers": true,
}
var runpodStringKeys = map[string]bool{
	"computeType": true, "desiredStatus": true, "endpointId": true, "id": true,
	"imageName": true, "name": true, "networkVolumeId": true, "templateId": true,
}

func (e *runpodExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !runpodActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Runpod", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := "/pods"
	query := url.Values{}
	notFoundAsInvalidInput := false
	switch req.ActionID {
	case "runpod.get_pod":
		id, err := providers.ProviderInputString(input, "podId")
		if err != nil {
			return nil, err
		}
		path = "/pods/" + url.PathEscape(id)
		notFoundAsInvalidInput = true
	case "runpod.list_pods":
		// query built below
	default:
		id, err := providers.ProviderInputString(input, "podId")
		if err != nil {
			return nil, err
		}
		suffix, action := "", ""
		switch req.ActionID {
		case "runpod.start_pod":
			suffix, action, method = "/start", "start", http.MethodPost
		case "runpod.stop_pod":
			suffix, action, method = "/stop", "stop", http.MethodPost
		case "runpod.restart_pod":
			suffix, action, method = "/restart", "restart", http.MethodPost
		case "runpod.reset_pod":
			suffix, action, method = "/reset", "reset", http.MethodPost
		default:
			action, method = "delete", http.MethodDelete
		}
		path = "/pods/" + url.PathEscape(id) + suffix
		notFoundAsInvalidInput = true
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  method,
			URL:     providers.ProviderURL(e.baseURL, path, query),
			Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(runpodStatusError(raw, status, notFoundAsInvalidInput), secret)
		}
		return map[string]any{"podId": id, "action": action, "success": true}, nil
	}

	for key, value := range input {
		if !runpodArrayKeys[key] && !runpodBoolKeys[key] && !runpodStringKeys[key] {
			continue
		}
		if runpodArrayKeys[key] {
			items, _, err := providers.ProviderOptionalStrings(input, key)
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				query.Add(key, item)
			}
			continue
		}
		if runpodBoolKeys[key] {
			flag, ok, err := providers.ProviderOptionalBool(input, key)
			if err != nil {
				return nil, err
			}
			if ok {
				query.Set(key, strconv.FormatBool(flag))
			}
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			query.Set(key, text)
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(runpodStatusError(raw, status, notFoundAsInvalidInput), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "runpod.list_pods" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Runpod returned an invalid Pods payload.")
		}
		pods := make([]map[string]any, 0, len(items))
		for _, item := range items {
			pod, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Runpod returned an invalid Pod payload.")
			}
			pods = append(pods, pod)
		}
		return map[string]any{"pods": pods}, nil
	}
	pod, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Runpod returned an invalid Pod payload.")
	}
	return map[string]any{"pod": pod}, nil
}

func runpodStatusError(raw []byte, status int, notFoundAsInvalidInput bool) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if status == http.StatusNotFound && notFoundAsInvalidInput {
		if message == "" {
			message = "Runpod Pod was not found."
		}
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
