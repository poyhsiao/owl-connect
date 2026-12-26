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

const memosAttachmentMaxBytes = 20 << 20

type memosExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewMemosExecutor() *memosExecutor {
	return &memosExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *memosExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "memos.create_memo", "memos.list_memos", "memos.get_memo", "memos.update_memo",
		"memos.delete_memo", "memos.upload_attachment", "memos.list_attachments",
		"memos.get_attachment", "memos.delete_attachment", "memos.list_memo_attachments",
		"memos.set_memo_attachments", "memos.get_current_user", "memos.list_users", "memos.get_user":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Memos", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL, err := e.memosBaseURL(req.Credentials)
	if err != nil {
		return nil, err
	}

	call := func(method, path string, query url.Values, body any) (map[string]any, error) {
		return memosCall(ctx, e.client, baseURL, auth.HeaderValue, secret, method, path, query, body)
	}

	switch req.ActionID {
	case "memos.create_memo":
		content, err := providers.ProviderInputString(req.Input, "content")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if memoID := providers.ProviderOptionalString(req.Input, "memoId"); memoID != "" {
			query.Set("memoId", memoID)
		}
		body := map[string]any{"content": content}
		for _, field := range []string{"visibility", "createTime", "pinned", "location"} {
			if value, ok := req.Input[field]; ok && value != nil {
				body[field] = value
			}
		}
		payload, err := call(http.MethodPost, "/memos", query, body)
		if err != nil {
			return nil, err
		}
		return map[string]any{"memo": payload}, nil

	case "memos.list_memos":
		payload, err := call(http.MethodGet, "/memos", memosListQuery(req.Input, []string{
			"pageSize", "pageToken", "state", "orderBy", "filter", "showDeleted",
		}), nil)
		if err != nil {
			return nil, err
		}
		return memosCollectionOutput(payload, "memos", "list memos")

	case "memos.get_memo":
		name, err := memosResourcePath(req.Input, "name", "memos")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/"+name, nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"memo": payload}, nil

	case "memos.update_memo":
		name, err := memosResourcePath(req.Input, "name", "memos")
		if err != nil {
			return nil, err
		}
		mask := []string{}
		for inputName, maskName := range map[string]string{
			"content": "content", "visibility": "visibility", "pinned": "pinned",
			"state": "state", "createTime": "create_time", "location": "location",
		} {
			if _, ok := req.Input[inputName]; ok {
				mask = append(mask, maskName)
			}
		}
		if len(mask) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one memo field to update.")
		}
		body := map[string]any{"name": name}
		for _, field := range []string{"content", "visibility", "pinned", "state", "createTime", "location"} {
			if value, ok := req.Input[field]; ok && value != nil {
				body[field] = value
			}
		}
		payload, err := call(http.MethodPatch, "/"+name, url.Values{"updateMask": {strings.Join(mask, ",")}}, body)
		if err != nil {
			return nil, err
		}
		return map[string]any{"memo": payload}, nil

	case "memos.delete_memo":
		name, err := memosResourcePath(req.Input, "name", "memos")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if force, ok, err := memosOptionalBool(req.Input, "force"); err != nil {
			return nil, err
		} else if ok {
			query.Set("force", strconv.FormatBool(force))
		}
		if _, err := call(http.MethodDelete, "/"+name, query, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "name": name}, nil

	case "memos.upload_attachment":
		fileURL, err := providers.ProviderInputString(req.Input, "fileUrl")
		if err != nil {
			return nil, err
		}
		filename, err := providers.ProviderInputString(req.Input, "filename")
		if err != nil {
			return nil, err
		}
		bytes, contentType, err := e.downloadAttachment(ctx, fileURL, providers.ProviderOptionalString(req.Input, "type"))
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if attachmentID := providers.ProviderOptionalString(req.Input, "attachmentId"); attachmentID != "" {
			query.Set("attachmentId", attachmentID)
		}
		body := map[string]any{
			"filename": filename,
			"content":  base64.StdEncoding.EncodeToString(bytes),
			"type":     contentType,
		}
		if memo := providers.ProviderOptionalString(req.Input, "memo"); memo != "" {
			body["memo"] = memo
		}
		payload, err := call(http.MethodPost, "/attachments", query, body)
		if err != nil {
			return nil, err
		}
		return map[string]any{"attachment": payload}, nil

	case "memos.list_attachments":
		payload, err := call(http.MethodGet, "/attachments", memosListQuery(req.Input, []string{
			"pageSize", "pageToken", "filter", "orderBy",
		}), nil)
		if err != nil {
			return nil, err
		}
		return memosCollectionOutput(payload, "attachments", "list attachments")

	case "memos.get_attachment":
		name, err := memosResourcePath(req.Input, "name", "attachments")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/"+name, nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"attachment": payload}, nil

	case "memos.delete_attachment":
		name, err := memosResourcePath(req.Input, "name", "attachments")
		if err != nil {
			return nil, err
		}
		if _, err := call(http.MethodDelete, "/"+name, nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "name": name}, nil

	case "memos.list_memo_attachments":
		name, err := memosResourcePath(req.Input, "name", "memos")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "/"+name+"/attachments", memosListQuery(req.Input, []string{"pageSize", "pageToken"}), nil)
		if err != nil {
			return nil, err
		}
		return memosCollectionOutput(payload, "attachments", "list memo attachments")

	case "memos.set_memo_attachments":
		name, err := memosResourcePath(req.Input, "name", "memos")
		if err != nil {
			return nil, err
		}
		rawNames, ok := req.Input["attachmentNames"].([]any)
		if !ok || len(rawNames) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "attachmentNames must be a non-empty array of strings.")
		}
		names := make([]any, 0, len(rawNames))
		for _, item := range rawNames {
			text, ok := item.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "attachmentNames entries must be strings.")
			}
			if _, err := memosCheckResourceName(text, "attachments"); err != nil {
				return nil, err
			}
			names = append(names, map[string]any{"name": text})
		}
		body := map[string]any{"name": name, "attachments": names}
		bodyNames := make([]string, 0, len(rawNames))
		for _, item := range rawNames {
			bodyNames = append(bodyNames, item.(string))
		}
		if _, err := call(http.MethodPatch, "/"+name+"/attachments", nil, body); err != nil {
			return nil, err
		}
		return map[string]any{"updated": true, "name": name, "attachmentNames": bodyNames}, nil

	case "memos.get_current_user":
		payload, err := call(http.MethodGet, "/auth/me", nil, nil)
		if err != nil {
			return nil, err
		}
		user, err := memosObject(payload["user"], "get current user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil

	case "memos.list_users":
		payload, err := call(http.MethodGet, "/users", memosListQuery(req.Input, []string{
			"pageSize", "pageToken", "filter", "showDeleted",
		}), nil)
		if err != nil {
			return nil, err
		}
		return memosCollectionOutput(payload, "users", "list users")

	default:
		name, err := memosResourcePath(req.Input, "name", "users")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if mask := providers.ProviderOptionalString(req.Input, "readMask"); mask != "" {
			query.Set("readMask", mask)
		}
		payload, err := call(http.MethodGet, "/"+name, query, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": payload}, nil
	}
}

func (e *memosExecutor) memosBaseURL(credentials string) (string, error) {
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Memos Connection credential needs a baseUrl.")
	}
	raw := strings.TrimSpace(credential.BaseURL)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Memos Connection credential needs a baseUrl.")
	}
	if e.baseURL != "" && e.AllowPrivateNetwork {
		base := strings.TrimRight(e.baseURL, "/")
		if !strings.HasSuffix(base, "/api/v1") {
			base += "/api/v1"
		}
		return base, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an http(s) URL without credentials.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be a public http(s) URL.")
		}
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/api/v1") {
		path += "/api/v1"
	}
	parsed.Path = path
	return strings.TrimRight(parsed.String(), "/"), nil
}

func (e *memosExecutor) downloadAttachment(ctx context.Context, fileURL, mimeType string) ([]byte, string, error) {
	parsed, err := url.Parse(fileURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return nil, "", contract.Errorf(contract.ErrInvalidInput, "fileUrl must be an http(s) URL without credentials.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, "", contract.Errorf(contract.ErrInvalidInput, "fileUrl must be a public http(s) URL.")
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              fileURL,
		MaxResponseBytes: memosAttachmentMaxBytes,
	})
	if err != nil {
		return nil, "", err
	}
	if status < 200 || status >= 300 {
		return nil, "", providers.ProviderStatusError(status, "failed to fetch fileUrl")
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return raw, mimeType, nil
}

func memosCall(ctx context.Context, client *http.Client, baseURL, authorization, secret, method, path string, query url.Values, body any) (map[string]any, error) {
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": authorization},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, memosErrorMessage(payload)), secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		object = map[string]any{}
	}
	return object, nil
}

func memosErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return "Memos request failed."
	}
	if message, ok := object["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	return "Memos request failed."
}

func memosResourcePath(input map[string]any, name, collection string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	return memosCheckResourceName(value, collection)
}

func memosCheckResourceName(value, collection string) (string, error) {
	parts := strings.Split(value, "/")
	if len(parts) != 2 || parts[0] != collection || parts[1] == "" || parts[1] == "." || parts[1] == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "name must use the %s/{id} resource format.", collection)
	}
	return value, nil
}

func memosListQuery(input map[string]any, fields []string) url.Values {
	query := url.Values{}
	for _, field := range fields {
		if text := memosScalarString(input[field]); text != "" {
			query.Set(field, text)
		}
	}
	return query
}

func memosCollectionOutput(payload map[string]any, key, label string) (map[string]any, error) {
	items, ok := payload[key].([]any)
	if !ok {
		items = []any{}
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Memos %s response did not include an array.", label)
		}
	}
	var nextPageToken any
	if token, ok := payload["nextPageToken"].(string); ok && token != "" {
		nextPageToken = token
	}
	return map[string]any{key: items, "nextPageToken": nextPageToken}, nil
}

func memosObject(value any, label string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Memos %s response did not include an object.", label)
	}
	return object, nil
}

func memosOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return value, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func memosScalarString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}
