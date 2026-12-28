package devtools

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

const (
	bazhuayuOrigin = "https://openapi.bazhuayu.com"
	bazhuayuLabel  = "Bazhuayu"
)

type bazhuayuExecutor struct {
	client *http.Client
	origin string
}

func NewBazhuayuExecutor() *bazhuayuExecutor {
	return &bazhuayuExecutor{client: http.DefaultClient, origin: bazhuayuOrigin}
}

type bazhuayuCredential struct {
	username string
	password string
}

func readBazhuayuCredential(credentials string) (bazhuayuCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return bazhuayuCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Bazhuayu Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	cred := bazhuayuCredential{username: values["username"], password: values["password"]}
	if cred.username == "" || cred.password == "" {
		return bazhuayuCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Bazhuayu Connection credential needs username and password.")
	}
	return cred, nil
}

func (e *bazhuayuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := readBazhuayuCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, params, query, err := bazhuayuRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}

	secrets := []string{cred.password}
	token, err := e.accessToken(ctx, cred)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	secrets = append(secrets, token)

	target := e.origin + path
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + token,
		"user-agent":    providers.ProviderUserAgent,
	}
	var body any
	if query != nil {
		target += "?" + query.Encode()
	} else if params != nil {
		headers["content-type"] = "application/json"
		body = params
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(bazhuayuError(raw, status), secrets...)
	}
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Bazhuayu returned invalid JSON."), secrets...)
	}
	return envelope, nil
}

func (e *bazhuayuExecutor) accessToken(ctx context.Context, cred bazhuayuCredential) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.origin + "/token",
		Headers: map[string]string{
			"accept":       "application/json",
			"content-type": "application/json",
			"user-agent":   providers.ProviderUserAgent,
		},
		Body: map[string]any{"username": cred.username, "password": cred.password, "grant_type": "password"},
	})
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", bazhuayuError(raw, status)
	}
	var envelope struct {
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Data.AccessToken == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Bazhuayu token response missing access_token.")
	}
	return envelope.Data.AccessToken, nil
}

func bazhuayuRoute(actionID string, input map[string]any) (method, path string, body any, query url.Values, err error) {
	query = url.Values{}
	switch strings.TrimPrefix(actionID, "bazhuayu.") {
	case "list_task_groups":
		return http.MethodGet, "/taskGroup", nil, query, nil
	case "list_tasks":
		if id := providers.ProviderOptionalString(input, "taskGroupId"); id != "" {
			query.Set("taskGroupId", id)
		}
		return http.MethodGet, "/task/search", nil, query, nil
	case "get_task_actions":
		return http.MethodPost, "/task/getActions", bazhuayuPick(input, "taskIds", "actionTypes"), nil, nil
	case "copy_task":
		if _, err := providers.ProviderInputString(input, "taskId"); err != nil {
			return "", "", nil, nil, err
		}
		for _, key := range []string{"taskId", "taskGroupId"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		return http.MethodPost, "/task/copy", nil, query, nil
	case "update_task_parameters":
		return http.MethodPost, "/task/updateTaskParameters", bazhuayuPick(input, "taskId", "actions", "loopItems"), nil, nil
	case "update_loop_items":
		return http.MethodPost, "/task/updateLoopItems", input, nil, nil
	case "start_task":
		return http.MethodPost, "/cloudextraction/start", bazhuayuPick(input, "taskId"), nil, nil
	case "stop_task":
		return http.MethodPost, "/cloudextraction/stop", bazhuayuPick(input, "taskId"), nil, nil
	case "get_task_statuses":
		return http.MethodPost, "/cloudextraction/statuses/v2", bazhuayuPick(input, "taskIds"), nil, nil
	case "get_task_stats":
		return http.MethodGet, "/cloudextraction/task/stats", nil, query, nil
	case "list_subtask_statuses":
		bazhuayuQueryInt(query, input, "page")
		bazhuayuQueryInt(query, input, "size")
		if id := providers.ProviderOptionalString(input, "taskId"); id != "" {
			query.Set("taskId", id)
		}
		return http.MethodGet, "/cloudextraction/task/subtasks", nil, query, nil
	case "start_subtasks":
		return http.MethodPost, "/cloudextraction/subtasks:start", bazhuayuPick(input, "taskId", "subTaskIds"), nil, nil
	case "stop_subtasks":
		return http.MethodPost, "/cloudextraction/subtasks:stop", bazhuayuPick(input, "taskId", "subTaskIds"), nil, nil
	case "get_task_data":
		bazhuayuQueryInt(query, input, "offset")
		bazhuayuQueryInt(query, input, "size")
		if id := providers.ProviderOptionalString(input, "taskId"); id != "" {
			query.Set("taskId", id)
		}
		return http.MethodGet, "/data/all", nil, query, nil
	case "get_task_batch_data":
		bazhuayuQueryInt(query, input, "offset")
		bazhuayuQueryInt(query, input, "size")
		for _, key := range []string{"taskId", "lotNo"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		return http.MethodGet, "/data/lotno/all", nil, query, nil
	case "get_unexported_data":
		bazhuayuQueryInt(query, input, "size")
		if id := providers.ProviderOptionalString(input, "taskId"); id != "" {
			query.Set("taskId", id)
		}
		return http.MethodGet, "/data/notexported", nil, query, nil
	case "mark_data_exported":
		return http.MethodPost, "/data/markexported", bazhuayuPick(input, "taskId"), nil, nil
	case "query_task_analytics":
		if _, err := providers.ProviderInputString(input, "start"); err != nil {
			return "", "", nil, nil, err
		}
		if _, err := providers.ProviderInputString(input, "end"); err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/taskanalytics/queries", input, nil, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

func bazhuayuPick(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			out[key] = value
		}
	}
	return out
}

func bazhuayuQueryInt(query url.Values, input map[string]any, name string) {
	if value, ok, err := providers.ProviderOptionalInt(input, name); err == nil && ok {
		query.Set(name, fmt.Sprintf("%d", value))
	}
}

func bazhuayuError(raw []byte, status int) error {
	var payload struct {
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
		Data struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &payload)
	detail := payload.Error.Message
	if detail == "" {
		detail = payload.Data.Error.Message
	}
	if detail == "" {
		detail = payload.Message
	}
	if detail == "" {
		detail = providers.ProviderJSONErrorMessage(raw, "detail", "description")
	}
	if detail == "" {
		detail = fmt.Sprintf("%s request failed with HTTP %d", bazhuayuLabel, status)
	}
	return providers.ProviderStatusError(status, detail)
}
