package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const skyvernAPIBaseURL = "https://api.skyvern.com"

type skyvernExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSkyvernExecutor() *skyvernExecutor {
	return &skyvernExecutor{client: http.DefaultClient, baseURL: skyvernAPIBaseURL}
}

var skyvernSnakeKeys = map[string]string{
	"run_id":           "runId",
	"run_type":         "runType",
	"task_run_type":    "runType",
	"failure_reason":   "failureReason",
	"created_at":       "createdAt",
	"modified_at":      "modifiedAt",
	"started_at":       "startedAt",
	"finished_at":      "finishedAt",
	"recording_url":    "recordingUrl",
	"screenshot_urls":  "screenshotUrls",
	"downloaded_files": "downloadedFiles",
	"app_url":          "appUrl",
}

func (e *skyvernExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Skyvern")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	base := strings.TrimRight(e.baseURL, "/")

	var method, target string
	var body any
	var transform func(any) (any, error)

	switch req.ActionID {
	case "skyvern.run_task":
		prompt, err := providers.ProviderInputString(input, "prompt")
		if err != nil {
			return nil, err
		}
		payload := providers.ProviderPickMap(input, "url", "engine", "title", "dataExtractionSchema", "webhookUrl", "browserSessionId", "browserProfileId")
		payload["prompt"] = prompt
		for inputKey, jsonKey := range map[string]string{"maxSteps": "max_steps", "startFreshBrowser": "start_fresh_browser", "dataExtractionSchema": "data_extraction_schema", "webhookUrl": "webhook_url", "browserSessionId": "browser_session_id", "browserProfileId": "browser_profile_id"} {
			if value, ok := input[inputKey]; ok && value != nil {
				delete(payload, inputKey)
				payload[jsonKey] = value
			}
		}
		method, target, body = http.MethodPost, base+"/v1/run/tasks", payload
		transform = skyvernRun
	case "skyvern.get_run":
		runID, err := providers.ProviderInputString(input, "runId")
		if err != nil {
			return nil, err
		}
		method, target = http.MethodGet, base+"/v1/runs/"+providers.JSEncode(strings.TrimSpace(runID))
		transform = skyvernRun
	case "skyvern.cancel_run":
		runID, err := providers.ProviderInputString(input, "runId")
		if err != nil {
			return nil, err
		}
		method, target = http.MethodPost, base+"/v1/runs/"+providers.JSEncode(strings.TrimSpace(runID))+"/cancel"
		transform = func(any) (any, error) {
			return map[string]any{"runId": runID, "canceled": true}, nil
		}
	case "skyvern.list_runs":
		query := url.Values{}
		if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", providers.ProviderStringValue(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page_size", providers.ProviderStringValue(value))
		}
		if value := providers.ProviderOptionalString(input, "searchKey"); value != "" {
			query.Set("search_key", value)
		}
		for inputKey, queryKey := range map[string]string{"statuses": "status", "runTypes": "run_type"} {
			if items, ok, err := providers.ProviderStringList(input, inputKey); err != nil {
				return nil, err
			} else if ok {
				for _, item := range items {
					query.Add(queryKey, item)
				}
			}
		}
		method, target = http.MethodGet, base+"/v1/runs"
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		transform = skyvernRunList
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{
		"accept":       "application/json",
		"content-type": "application/json",
		"x-api-key":    secret,
		"user-agent":   providers.ProviderUserAgent,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Skyvern")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	out, err := transform(payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func skyvernRun(payload any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skyvern run response is invalid.")
	}
	runID, _ := object["run_id"].(string)
	status, _ := object["status"].(string)
	runType, _ := object["run_type"].(string)
	createdAt, _ := object["created_at"].(string)
	if runID == "" || status == "" || runType == "" || createdAt == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skyvern run response is missing run_id, status, run_type, and created_at.")
	}
	return map[string]any{"run": skyvernNormalizeRun(object)}, nil
}

func skyvernRunList(payload any) (any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skyvern returned an invalid run list.")
	}
	runs := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Skyvern returned an invalid run list item.")
		}
		runID, _ := object["run_id"].(string)
		status, _ := object["status"].(string)
		runType, _ := object["task_run_type"].(string)
		createdAt, _ := object["created_at"].(string)
		if runID == "" || status == "" || runType == "" || createdAt == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Skyvern run list item is missing required fields.")
		}
		runs = append(runs, skyvernNormalizeRun(object))
	}
	return map[string]any{"runs": runs}, nil
}

func skyvernNormalizeRun(object map[string]any) map[string]any {
	result := make(map[string]any, len(object))
	for key, value := range object {
		if _, renamed := skyvernSnakeKeys[key]; renamed || key == "task_run_id" {
			continue
		}
		result[key] = value
	}
	for snake, camel := range skyvernSnakeKeys {
		if value, exists := object[snake]; exists {
			result[camel] = value
		}
	}
	return result
}
