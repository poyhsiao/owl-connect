package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gumloopAPIBaseURL = "https://api.gumloop.com/api/v1"

type gumloopCredential struct {
	UserID string `json:"userId"`
}

type gumloopExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGumloopExecutor() *gumloopExecutor {
	return &gumloopExecutor{client: http.DefaultClient, baseURL: gumloopAPIBaseURL}
}

func (e *gumloopExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Gumloop", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential gumloopCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gumloop Connection credential must be JSON with an apiKey.")
	}

	userID, projectID, err := gumloopContext(req.Input, credential.UserID)
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	savedItemID, runID := "", ""
	switch req.ActionID {
	case "gumloop.list_saved_flows":
		path = "/list_saved_items"
	case "gumloop.list_workbooks":
		path = "/list_workbooks"
	case "gumloop.get_input_schema":
		path = "/get_inputs"
		savedItemID, err = providers.ProviderInputString(req.Input, "savedItemId")
		if err != nil {
			return nil, err
		}
		query.Set("saved_item_id", savedItemID)
	case "gumloop.list_run_history":
		path = "/get_plrun_saved_item_map"
		workbookID := providers.ProviderOptionalString(req.Input, "workbookId")
		savedItemID = providers.ProviderOptionalString(req.Input, "savedItemId")
		if workbookID == "" && savedItemID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Either workbookId or savedItemId is required.")
		}
		if workbookID != "" {
			query.Set("workbook_id", workbookID)
		}
		if savedItemID != "" {
			query.Set("saved_item_id", savedItemID)
		}
	case "gumloop.start_flow_run":
		method, path = http.MethodPost, "/start_pipeline"
		savedItemID, err = providers.ProviderInputString(req.Input, "savedItemId")
		if err != nil {
			return nil, err
		}
		body = map[string]any{}
		if inputs, ok := req.Input["inputs"].(map[string]any); ok {
			for key, value := range inputs {
				body[key] = value
			}
		} else if req.Input["inputs"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "inputs must be an object.")
		}
		body["saved_item_id"] = savedItemID
		body["user_id"] = userID
		if projectID != "" {
			body["project_id"] = projectID
		}
	case "gumloop.get_run_details":
		path = "/get_pl_run"
		runID, err = providers.ProviderInputString(req.Input, "runId")
		if err != nil {
			return nil, err
		}
		query.Set("run_id", runID)
	case "gumloop.kill_flow_run":
		method, path = http.MethodPost, "/kill_pipeline"
		runID, err = providers.ProviderInputString(req.Input, "runId")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"run_id": runID}
		if projectID != "" {
			body["project_id"] = projectID
		} else {
			body["user_id"] = userID
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if method == http.MethodGet {
		if projectID != "" {
			query.Set("project_id", projectID)
		} else {
			query.Set("user_id", userID)
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"x-auth-key":    userID,
		"accept":        "application/json",
	}
	if method == http.MethodPost {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, gumloopStatusError(status, providers.ProviderRedactKey(gumloopErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Gumloop response must be an object.")
	}

	return gumloopShape(req.ActionID, record, savedItemID, runID)
}

func gumloopContext(input map[string]any, storedUserID string) (string, string, error) {
	userID := providers.ProviderOptionalString(input, "userId")
	if userID == "" {
		userID = storedUserID
	}
	projectID := providers.ProviderOptionalString(input, "projectId")
	if userID == "" && projectID == "" {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "gumloop requires userId or projectId.")
	}
	if projectID != "" && userID == "" {
		userID = projectID
	}

	return userID, projectID, nil
}

func gumloopShape(actionID string, record map[string]any, savedItemID, runID string) (any, error) {
	switch actionID {
	case "gumloop.list_saved_flows":
		return map[string]any{"savedFlows": record["saved_items"], "raw": record}, nil
	case "gumloop.list_workbooks":
		return map[string]any{"workbooks": record["workbooks"], "raw": record}, nil
	case "gumloop.get_input_schema":
		return map[string]any{"inputs": record["inputs"], "raw": record}, nil
	case "gumloop.list_run_history":
		return map[string]any{"runHistory": record, "raw": record}, nil
	case "gumloop.start_flow_run":
		id, _ := record["run_id"].(string)
		if id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Gumloop start response did not include run_id.")
		}
		return map[string]any{
			"runId": id, "savedItemId": optionalGumloopString(record, "saved_item_id"),
			"workbookId": optionalGumloopString(record, "workbook_id"),
			"url":        optionalGumloopString(record, "url"), "raw": record,
		}, nil
	case "gumloop.get_run_details":
		state, _ := record["state"].(string)
		if state == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Gumloop run response did not include state.")
		}
		return map[string]any{
			"userId": optionalGumloopString(record, "user_id"), "state": state,
			"outputs": record["outputs"], "createdTs": optionalGumloopString(record, "created_ts"),
			"finishedTs": optionalGumloopString(record, "finished_ts"),
			"log":        record["log"], "raw": record,
		}, nil
	case "gumloop.kill_flow_run":
		id, _ := record["run_id"].(string)
		if id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Gumloop kill response did not include run_id.")
		}
		success, _ := record["success"].(bool)
		return map[string]any{"success": success, "runId": id, "raw": record}, nil
	default:
		return record, nil
	}
}

func optionalGumloopString(record map[string]any, key string) string {
	text, _ := record[key].(string)

	return text
}

func gumloopStatusError(status int, message string) error {
	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func gumloopErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"detail", "message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}

	return fmt.Sprintf("Gumloop request failed with status %d", status)
}
