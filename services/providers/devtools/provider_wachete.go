package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const wacheteAPIBaseURL = "https://api.wachete.com"

type wacheteExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWacheteExecutor() *wacheteExecutor {
	return &wacheteExecutor{client: http.DefaultClient, baseURL: wacheteAPIBaseURL}
}

func (e *wacheteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, userID, err := wacheteCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	loginPayload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + "/thirdparty/v1/user/apilogin",
		Body:   map[string]any{"userId": userID, "apiKey": apiKey},
	}, "Wachete", apiKey)
	if err != nil {
		return nil, err
	}
	loginObject, ok := loginPayload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wachete login response must be an object.")
	}
	token, _ := loginObject["token"].(string)
	if token == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wachete login response did not include a token.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var body any
	var deletedID string
	query := url.Values{}
	switch req.ActionID {
	case "wachete.create_or_update_monitor":
		method, path = http.MethodPut, "/thirdparty/v1/task"
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		if _, err := providers.ProviderInputString(input, "url"); err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		body = providers.ProviderPickMap(input, "id", "name", "url", "xPath", "excludeXPath", "regex", "alerts",
			"recurrenceInSeconds", "folderId", "notificationEndpoints", "dynamicContent", "scrollPage",
			"ignoreInvalidPages", "collectRawHtml", "jobType", "note")
	case "wachete.get_monitor", "wachete.delete_monitor":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		path = "/thirdparty/v1/task/" + providers.JSEncode(id)
		if req.ActionID == "wachete.delete_monitor" {
			method, deletedID = http.MethodDelete, id
		} else {
			method = http.MethodGet
		}
	case "wachete.get_monitor_history":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		method, path = http.MethodGet, "/thirdparty/v1/data/list/"+providers.JSEncode(id)
		wacheteQuery(query, input, "from", "to", "count", "returnDiff", "continuationToken")
	case "wachete.list_folder_content":
		method, path = http.MethodGet, "/thirdparty/v1/folder/list"
		wacheteQuery(query, input, "parentId", "continuationToken")
	case "wachete.list_notifications":
		method, path = http.MethodGet, "/thirdparty/v1/notification/list"
		wacheteQuery(query, input, "taskId", "from", "to", "count", "html", "continuationToken")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"authorization": "Bearer " + token},
	}, "Wachete", apiKey)
	if err != nil {
		return nil, providers.ProviderRedactError(err, token)
	}
	if deletedID != "" {
		return map[string]any{"deleted": true, "id": deletedID}, nil
	}
	return wacheteTransform(req.ActionID, payload)
}

func wacheteCredential(credentials string) (apiKey, userID string, err error) {
	apiKey, err = providers.ProviderAPIKey(credentials, "Wachete", true)
	if err != nil {
		return "", "", err
	}
	var credential struct {
		UserID string `json:"userId"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Wachete Connection credential must be JSON with an apiKey.")
	}
	userID = strings.TrimSpace(credential.UserID)
	if userID == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "Wachete requires userId in the Connection credential.")
	}
	return apiKey, userID, nil
}

func wacheteQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := input[key]; value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
}

func wacheteTransform(action string, payload any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wachete response must be an object.")
	}
	switch action {
	case "wachete.create_or_update_monitor", "wachete.get_monitor":
		return map[string]any{"monitor": object}, nil
	case "wachete.list_folder_content":
		subfolders, _ := object["subfolders"].([]any)
		tasks, _ := object["tasks"].([]any)
		path, _ := object["path"].([]any)
		return map[string]any{
			"subfolders": subfolders, "monitors": tasks, "path": path,
			"continuationToken": providers.ProviderNullableString(object["continuationToken"]),
		}, nil
	case "wachete.get_monitor_history":
		data, _ := object["data"].([]any)
		return map[string]any{
			"history": data, "continuationToken": providers.ProviderNullableString(object["continuationToken"]),
		}, nil
	case "wachete.list_notifications":
		data, _ := object["data"].([]any)
		return map[string]any{
			"notifications": data, "continuationToken": providers.ProviderNullableString(object["continuationToken"]),
		}, nil
	}
	return payload, nil
}
