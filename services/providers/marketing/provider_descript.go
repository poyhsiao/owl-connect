package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const descriptAPIBaseURL = "https://descriptapi.com/v1/"

var descriptFieldNames = map[string]string{
	"projectId": "project_id", "projectName": "project_name", "compositionId": "composition_id",
	"teamAccess": "team_access", "callbackUrl": "callback_url", "folderName": "folder_name",
	"mediaType": "media_type", "accessLevel": "access_level", "folderPath": "folder_path",
	"createdBy": "created_by", "createdAfter": "created_after", "createdBefore": "created_before",
	"updatedAfter": "updated_after", "updatedBefore": "updated_before",
}

type descriptExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDescriptExecutor() *descriptExecutor {
	return &descriptExecutor{client: http.DefaultClient, baseURL: descriptAPIBaseURL}
}

var descriptActionNames = map[string]bool{
	"descript.list_projects":     true,
	"descript.get_project":       true,
	"descript.list_jobs":         true,
	"descript.get_job":           true,
	"descript.cancel_job":        true,
	"descript.list_agent_models": true,
	"descript.prompt_agent":      true,
	"descript.import_media":      true,
	"descript.publish_project":   true,
}

func (e *descriptExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !descriptActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Descript", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var query url.Values
	var body any
	switch req.ActionID {
	case "descript.list_projects":
		path, query = "projects", descriptQuery(req.Input)
	case "descript.get_project":
		id, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "projects/" + providers.JSEncode(id)
	case "descript.list_jobs":
		path, query = "jobs", descriptQuery(req.Input)
	case "descript.get_job", "descript.cancel_job":
		id, err := providers.ProviderInputString(req.Input, "jobId")
		if err != nil {
			return nil, err
		}
		path = "jobs/" + providers.JSEncode(id)
		if req.ActionID == "descript.cancel_job" {
			method = http.MethodDelete
		}
	case "descript.list_agent_models":
		path = "agent/models"
	case "descript.prompt_agent":
		if err := descriptExactlyOneProjectTarget(req.Input); err != nil {
			return nil, err
		}
		if providers.ProviderOptionalString(req.Input, "compositionId") != "" && providers.ProviderOptionalString(req.Input, "projectId") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "compositionId requires an existing projectId.")
		}
		if _, err := providers.ProviderInputString(req.Input, "prompt"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "jobs/agent", descriptBody(req.Input)
	case "descript.import_media":
		if err := descriptExactlyOneProjectTarget(req.Input); err != nil {
			return nil, err
		}
		payload, err := descriptImportBody(req.Input)
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "jobs/import/project_media", payload
	case "descript.publish_project":
		if _, err := providers.ProviderInputString(req.Input, "projectId"); err != nil {
			return nil, err
		}
		if providers.ProviderOptionalString(req.Input, "mediaType") == "Audio" && req.Input["resolution"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "resolution is only valid when mediaType is Video.")
		}
		method, path, body = http.MethodPost, "jobs/publish", descriptBody(req.Input)
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := descriptErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	record, _ := payload.(map[string]any)
	switch req.ActionID {
	case "descript.list_projects", "descript.list_jobs":
		items, _ := record["data"].([]any)
		pagination, _ := record["pagination"].(map[string]any)
		outputKey := "projects"
		if req.ActionID == "descript.list_jobs" {
			outputKey = "jobs"
		}
		return map[string]any{outputKey: items, "pagination": pagination, "raw": payload}, nil
	case "descript.get_project":
		return map[string]any{"project": record}, nil
	case "descript.get_job":
		return map[string]any{"status": descriptJobStatus(record), "job": record}, nil
	case "descript.cancel_job":
		return map[string]any{"cancelled": true}, nil
	case "descript.list_agent_models":
		models, _ := record["availableModels"].([]any)
		aliases, _ := record["aliases"].([]any)
		return map[string]any{"availableModels": models, "aliases": aliases, "raw": payload}, nil
	default:
		return map[string]any{
			"jobId": record["job_id"], "projectId": record["project_id"],
			"projectUrl": record["project_url"], "raw": payload,
		}, nil
	}
}

func descriptExactlyOneProjectTarget(input map[string]any) error {
	id := providers.ProviderOptionalString(input, "projectId")
	name := providers.ProviderOptionalString(input, "projectName")
	if (id != "") == (name != "") {
		return contract.Errorf(contract.ErrInvalidInput, "exactly one of projectId or projectName is required.")
	}

	return nil
}

func descriptFields(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		if renamed, ok := descriptFieldNames[key]; ok {
			out[renamed] = value
			continue
		}
		out[key] = value
	}

	return out
}

func descriptQuery(input map[string]any) url.Values {
	fields := descriptFields(input)
	query := url.Values{}
	for key, value := range fields {
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case bool:
			query.Set(key, "true")
			if !typed {
				query.Set(key, "false")
			}
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(typed))
		}
	}

	return query
}

func descriptBody(input map[string]any) map[string]any {
	return descriptFields(input)
}

func descriptImportBody(input map[string]any) (map[string]any, error) {
	body := descriptFields(input)
	delete(body, "media")
	delete(body, "compositions")
	delete(body, "add_media")
	delete(body, "add_compositions")
	media, ok := input["media"].([]any)
	if !ok || len(media) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "media must be a non-empty array.")
	}
	seen := make(map[string]bool, len(media))
	addMedia := make(map[string]any, len(media))
	for i, item := range media {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "media[%d] must be an object.", i)
		}
		name, err := providers.ProviderInputString(record, "name")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "media[%d].name is required.", i)
		}
		if seen[name] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "media contains duplicate name: %s", name)
		}
		seen[name] = true
		mediaURL, err := providers.ProviderInputString(record, "url")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "media[%d].url is required.", i)
		}
		addMedia[name] = map[string]any{"url": mediaURL}
	}
	body["add_media"] = addMedia
	if compositions, ok := input["compositions"]; ok && compositions != nil {
		body["add_compositions"] = compositions
	}

	return body, nil
}

func descriptJobStatus(job map[string]any) string {
	state, _ := job["job_state"].(string)
	if state == "queued" || state == "running" {
		return state
	}
	result, _ := job["result"].(map[string]any)
	resultStatus, _ := result["status"].(string)
	switch {
	case resultStatus == "success":
		return "succeeded"
	case resultStatus == "error":
		return "failed"
	case state == "cancelled" || resultStatus == "cancelled":
		return "cancelled"
	default:
		return "unknown"
	}
}

func descriptErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}
	if message, ok := record["error"].(string); ok {
		return message
	}

	return ""
}
