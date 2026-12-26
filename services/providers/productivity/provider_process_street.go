package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const processStreetAPIBaseURL = "https://public-api.process.st/api/v1.1"

type processStreetExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProcessStreetExecutor() *processStreetExecutor {
	return &processStreetExecutor{client: http.DefaultClient, baseURL: processStreetAPIBaseURL}
}

var processStreetActionNames = map[string]bool{
	"process_street.list_workflows":                  true,
	"process_street.get_workflow":                    true,
	"process_street.create_workflow_run":             true,
	"process_street.list_workflow_runs":              true,
	"process_street.get_workflow_run":                true,
	"process_street.list_workflow_tasks":             true,
	"process_street.update_workflow_task":            true,
	"process_street.list_workflow_form_fields":       true,
	"process_street.list_workflow_run_form_fields":   true,
	"process_street.update_workflow_run_form_fields": true,
}

func (e *processStreetExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !processStreetActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Process Street", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	allowEmpty := false
	switch req.ActionID {
	case "process_street.list_workflows":
		path = "/workflows"
		processStreetSetQuery(query, "name", req.Input["name"])
		processStreetSetQuery(query, "_", req.Input["cursor"])
	case "process_street.get_workflow":
		id, err := providers.ProviderInputString(req.Input, "workflowId")
		if err != nil {
			return nil, err
		}
		path = "/workflows/" + providers.JSEncode(id)
	case "process_street.create_workflow_run":
		workflowID, err := providers.ProviderInputString(req.Input, "workflowId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/workflow-runs"
		body = map[string]any{"workflowId": workflowID}
		for _, key := range []string{"name", "dueDate", "referenceId"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				body[key] = value
			}
		}
		if shared, ok, err := providers.ProviderOptionalBool(req.Input, "shared"); err != nil {
			return nil, err
		} else if ok {
			body["shared"] = shared
		}
	case "process_street.list_workflow_runs":
		path = "/workflow-runs"
		processStreetSetQuery(query, "workflowId", req.Input["workflowId"])
		if req.Input["status"] != nil {
			status, err := providers.ProviderInputStrings(req.Input, "status")
			if err != nil {
				return nil, err
			}
			query.Set("status", strings.Join(status, ","))
		}
		processStreetSetQuery(query, "_", req.Input["cursor"])
	case "process_street.get_workflow_run":
		id, err := providers.ProviderInputString(req.Input, "workflowRunId")
		if err != nil {
			return nil, err
		}
		path = "/workflow-runs/" + providers.JSEncode(id)
	case "process_street.list_workflow_tasks":
		id, err := providers.ProviderInputString(req.Input, "workflowRunId")
		if err != nil {
			return nil, err
		}
		path = "/workflow-runs/" + providers.JSEncode(id) + "/tasks"
		processStreetSetQuery(query, "_", req.Input["cursor"])
	case "process_street.update_workflow_task":
		runID, err := providers.ProviderInputString(req.Input, "workflowRunId")
		if err != nil {
			return nil, err
		}
		taskID, err := providers.ProviderInputString(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		status, err := providers.ProviderInputString(req.Input, "status")
		if err != nil {
			return nil, err
		}
		method, path, allowEmpty = http.MethodPut, "/workflow-runs/"+providers.JSEncode(runID)+"/tasks/"+providers.JSEncode(taskID), true
		body = map[string]any{"status": status}
		if due := providers.ProviderOptionalString(req.Input, "dueDate"); due != "" {
			body["dueDate"] = due
		}
	case "process_street.list_workflow_form_fields":
		id, err := providers.ProviderInputString(req.Input, "workflowId")
		if err != nil {
			return nil, err
		}
		path = "/workflows/" + providers.JSEncode(id) + "/form-fields"
		processStreetSetQuery(query, "_", req.Input["cursor"])
	case "process_street.list_workflow_run_form_fields":
		id, err := providers.ProviderInputString(req.Input, "workflowRunId")
		if err != nil {
			return nil, err
		}
		path = "/workflow-runs/" + providers.JSEncode(id) + "/form-fields"
		processStreetSetQuery(query, "_", req.Input["cursor"])
	case "process_street.update_workflow_run_form_fields":
		id, err := providers.ProviderInputString(req.Input, "workflowRunId")
		if err != nil {
			return nil, err
		}
		fields, ok := req.Input["fields"].([]any)
		if !ok || len(fields) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be a non-empty array.")
		}
		method, path = http.MethodPost, "/workflow-runs/"+providers.JSEncode(id)+"/form-fields"
		body = map[string]any{"fields": fields}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "X-API-Key": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if allowEmpty && len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{"ok": true}, nil
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
		}
		if status < 500 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	result, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Process Street returned an invalid response.")
	}
	if req.ActionID == "process_street.update_workflow_task" {
		return map[string]any{"ok": true}, nil
	}
	return result, nil
}

func processStreetSetQuery(query url.Values, name string, value any) {
	text, ok := value.(string)
	if ok && strings.TrimSpace(text) != "" {
		query.Set(name, text)
	}
}
