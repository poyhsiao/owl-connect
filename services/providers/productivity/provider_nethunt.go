package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const nethuntAPIBaseURL = "https://nethunt.com/api/v1/zapier"

type nethuntCredential struct {
	APIKey string `json:"apiKey"`
	Email  string `json:"email"`
}

type nethuntExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNethuntExecutor() *nethuntExecutor {
	return &nethuntExecutor{client: http.DefaultClient, baseURL: nethuntAPIBaseURL}
}

var nethuntActionNames = map[string]bool{
	"nethunt.auth_test":             true,
	"nethunt.create_call_log":       true,
	"nethunt.create_comment":        true,
	"nethunt.create_record":         true,
	"nethunt.delete_record":         true,
	"nethunt.find_records":          true,
	"nethunt.list_folder_fields":    true,
	"nethunt.list_new_call_logs":    true,
	"nethunt.list_new_comments":     true,
	"nethunt.list_new_records":      true,
	"nethunt.list_readable_folders": true,
	"nethunt.list_record_changes":   true,
	"nethunt.list_updated_records":  true,
	"nethunt.list_writable_folders": true,
	"nethunt.update_record":         true,
}

func (e *nethuntExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nethuntActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential nethuntCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The NetHunt Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The NetHunt Connection credential must be JSON.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.Email = strings.TrimSpace(credential.Email)
	if credential.APIKey == "" || credential.Email == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The NetHunt Connection credential needs apiKey and email.")
	}
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.Email+":"+credential.APIKey))

	method, path := http.MethodGet, ""
	var query url.Values
	var body any
	switch req.ActionID {
	case "nethunt.auth_test":
		path = "/triggers/auth-test"
	case "nethunt.list_readable_folders":
		path = "/triggers/readable-folder"
	case "nethunt.list_writable_folders":
		path = "/triggers/writable-folder"
	case "nethunt.list_folder_fields":
		folderID, err := providers.ProviderInputString(req.Input, "folderId")
		if err != nil {
			return nil, err
		}
		path = "/triggers/folder-field/" + providers.JSEncode(folderID)
	case "nethunt.find_records":
		folderID, err := providers.ProviderInputString(req.Input, "folderId")
		if err != nil {
			return nil, err
		}
		if providers.ProviderOptionalString(req.Input, "recordId") == "" && providers.ProviderOptionalString(req.Input, "query") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "recordId or query is required.")
		}
		path = "/searches/find-record/" + providers.JSEncode(folderID)
		query = nethuntQuery(req.Input, "recordId", "query", "limit")
	case "nethunt.list_new_records", "nethunt.list_new_comments", "nethunt.list_new_call_logs":
		folderID, err := providers.ProviderInputString(req.Input, "folderId")
		if err != nil {
			return nil, err
		}
		prefix := map[string]string{
			"nethunt.list_new_records":   "/triggers/new-record/",
			"nethunt.list_new_comments":  "/triggers/new-comment/",
			"nethunt.list_new_call_logs": "/triggers/new-call-log/",
		}[req.ActionID]
		path = prefix + providers.JSEncode(folderID)
		query = nethuntQuery(req.Input, "since", "limit")
	case "nethunt.list_updated_records", "nethunt.list_record_changes":
		folderID, err := providers.ProviderInputString(req.Input, "folderId")
		if err != nil {
			return nil, err
		}
		prefix := "/triggers/updated-record/"
		if req.ActionID == "nethunt.list_record_changes" {
			prefix = "/triggers/record-change/"
		}
		path = prefix + providers.JSEncode(folderID)
		query = nethuntQuery(req.Input, "recordId", "since", "limit")
		if fields, ok := req.Input["fieldName"].([]any); ok {
			for _, item := range fields {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					query.Add("fieldName", strings.TrimSpace(text))
				}
			}
		}
	case "nethunt.create_record":
		folderID, err := providers.ProviderInputString(req.Input, "folderId")
		if err != nil {
			return nil, err
		}
		timeZone, err := providers.ProviderInputString(req.Input, "timeZone")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/actions/create-record/"+providers.JSEncode(folderID)
		body = map[string]any{"timeZone": timeZone, "fields": req.Input["fields"]}
	case "nethunt.update_record":
		recordID, err := providers.ProviderInputString(req.Input, "recordId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/actions/update-record/"+providers.JSEncode(recordID)
		query = nethuntQuery(req.Input, "overwrite")
		body = map[string]any{"fieldActions": req.Input["fieldActions"]}
	case "nethunt.delete_record":
		recordID, err := providers.ProviderInputString(req.Input, "recordId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/actions/delete-record/"+providers.JSEncode(recordID)
	case "nethunt.create_comment":
		recordID, err := providers.ProviderInputString(req.Input, "recordId")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/actions/create-comment/"+providers.JSEncode(recordID)
		body = map[string]any{"text": text}
	case "nethunt.create_call_log":
		recordID, err := providers.ProviderInputString(req.Input, "recordId")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/actions/create-call-log/"+providers.JSEncode(recordID)
		payload := map[string]any{"text": text}
		if timeValue, ok := req.Input["time"].(string); ok && timeValue != "" {
			payload["time"] = timeValue
		}
		if duration, ok, err := providers.ProviderOptionalNumber(req.Input, "duration"); err != nil {
			return nil, err
		} else if ok {
			payload["duration"] = duration
		}
		body = payload
	}

	headers := map[string]string{"Authorization": auth}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status >= 400 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, nethuntErrorMessage(raw)), credential.APIKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	switch req.ActionID {
	case "nethunt.auth_test":
		if items, ok := payload.([]any); ok {
			if len(items) > 0 {
				return items[0], nil
			}
			return map[string]any{}, nil
		}
		return payload, nil
	case "nethunt.delete_record":
		return map[string]any{"deleted": true}, nil
	case "nethunt.list_readable_folders", "nethunt.list_writable_folders":
		return map[string]any{"folders": payload}, nil
	case "nethunt.list_folder_fields":
		return map[string]any{"fields": payload}, nil
	case "nethunt.find_records", "nethunt.list_new_records", "nethunt.list_updated_records":
		return map[string]any{"records": payload}, nil
	case "nethunt.list_record_changes":
		return map[string]any{"changes": payload}, nil
	case "nethunt.list_new_comments":
		return map[string]any{"comments": payload}, nil
	case "nethunt.list_new_call_logs":
		return map[string]any{"callLogs": payload}, nil
	case "nethunt.create_record", "nethunt.update_record":
		return map[string]any{"record": payload}, nil
	case "nethunt.create_comment":
		return map[string]any{"comment": payload}, nil
	default:
		return map[string]any{"callLog": payload}, nil
	}
}

func nethuntQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		switch value := input[key].(type) {
		case string:
			if value != "" {
				query.Set(key, value)
			}
		case bool:
			query.Set(key, strconv.FormatBool(value))
		case float64:
			query.Set(key, providers.ProviderStringValue(value))
		case int:
			query.Set(key, strconv.Itoa(value))
		}
	}
	return query
}

func nethuntErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "NetHunt")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"message", "error", "errorMessage", "description"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
