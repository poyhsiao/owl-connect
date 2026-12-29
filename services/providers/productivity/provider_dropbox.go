package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dropboxAPIBaseURL = "https://api.dropboxapi.com/2"

type DropboxRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var dropboxRequiredFields = map[string][]string{
	"dropbox.copy":                      []string{"fromPath", "toPath"},
	"dropbox.create_folder":             []string{"path"},
	"dropbox.create_shared_link":        []string{"path"},
	"dropbox.delete":                    []string{"path"},
	"dropbox.download_file":             []string{"path"},
	"dropbox.get_current_account":       nil,
	"dropbox.get_metadata":              []string{"path"},
	"dropbox.get_shared_link_file":      []string{"url"},
	"dropbox.get_shared_link_metadata":  []string{"url"},
	"dropbox.get_tags":                  []string{"paths"},
	"dropbox.get_temporary_link":        []string{"path"},
	"dropbox.list_folder":               nil,
	"dropbox.list_folder_continue":      []string{"cursor"},
	"dropbox.list_revisions":            []string{"path"},
	"dropbox.list_shared_links":         nil,
	"dropbox.modify_shared_link":        []string{"url"},
	"dropbox.move":                      []string{"fromPath", "toPath"},
	"dropbox.restore":                   []string{"path", "rev"},
	"dropbox.revoke_shared_link":        []string{"url"},
	"dropbox.save_url":                  []string{"path", "url"},
	"dropbox.save_url_check_job_status": []string{"asyncJobId"},
	"dropbox.search_files":              []string{"query"},
	"dropbox.search_files_continue":     []string{"cursor"},
	"dropbox.upload_file":               []string{"path"},
}

var dropboxRoutes = map[string]DropboxRoute{
	"dropbox.copy": {
		Method: "POST",
		Path:   "/files/copy_v2",
		Body:   []string{"fromPath", "toPath", "autorename", "allowOwnershipTransfer"},
	},
	"dropbox.create_folder": {
		Method: "POST",
		Path:   "/files/create_folder_v2",
		Body:   []string{"path", "autorename"},
	},
	"dropbox.create_shared_link": {
		Method: "POST",
		Path:   "/sharing/create_shared_link_with_settings",
		Body:   []string{"path", "requestedVisibility", "audience", "access", "allowDownload", "password", "expiresAt"},
	},
	"dropbox.delete": {
		Method: "POST",
		Path:   "/files/delete_v2",
		Body:   []string{"path", "parentRev"},
	},
	"dropbox.download_file": {
		Method: "POST",
		Path:   "/files/download",
		Body:   []string{"path"},
	},
	"dropbox.get_current_account": {
		Method: "POST",
		Path:   "/users/get_current_account",
	},
	"dropbox.get_metadata": {
		Method: "POST",
		Path:   "/files/get_metadata",
		Body:   []string{"path", "includeDeleted", "includeHasExplicitSharedMembers"},
	},
	"dropbox.get_shared_link_file": {
		Method: "POST",
		Path:   "/sharing/get_shared_link_file",
		Body:   []string{"url", "path"},
	},
	"dropbox.get_shared_link_metadata": {
		Method: "POST",
		Path:   "/sharing/get_shared_link_metadata",
		Body:   []string{"url", "path"},
	},
	"dropbox.get_tags": {
		Method: "POST",
		Path:   "/files/tags/get",
		Body:   []string{"paths"},
	},
	"dropbox.get_temporary_link": {
		Method: "POST",
		Path:   "/files/get_temporary_link",
		Body:   []string{"path"},
	},
	"dropbox.list_folder": {
		Method: "POST",
		Path:   "/files/list_folder",
		Body:   []string{"path", "recursive", "includeDeleted", "includeMountedFolders", "includeHasExplicitSharedMembers", "limit"},
	},
	"dropbox.list_folder_continue": {
		Method: "POST",
		Path:   "/files/list_folder/continue",
		Body:   []string{"cursor"},
	},
	"dropbox.list_revisions": {
		Method: "POST",
		Path:   "/files/list_revisions",
		Body:   []string{"path", "mode", "beforeRev", "limit"},
	},
	"dropbox.list_shared_links": {
		Method: "POST",
		Path:   "/sharing/list_shared_links",
		Body:   []string{"path", "cursor", "directOnly"},
	},
	"dropbox.modify_shared_link": {
		Method: "POST",
		Path:   "/sharing/modify_shared_link_settings",
		Body:   []string{"url", "requestedVisibility", "audience", "access", "allowDownload", "password", "expiresAt", "removeExpiration"},
	},
	"dropbox.move": {
		Method: "POST",
		Path:   "/files/move_v2",
		Body:   []string{"fromPath", "toPath", "autorename", "allowOwnershipTransfer"},
	},
	"dropbox.restore": {
		Method: "POST",
		Path:   "/files/restore",
		Body:   []string{"path", "rev"},
	},
	"dropbox.revoke_shared_link": {
		Method: "POST",
		Path:   "/sharing/revoke_shared_link",
		Body:   []string{"url"},
	},
	"dropbox.save_url": {
		Method: "POST",
		Path:   "/files/save_url",
		Body:   []string{"path", "url"},
	},
	"dropbox.save_url_check_job_status": {
		Method: "POST",
		Path:   "/files/save_url/check_job_status",
		Body:   []string{"asyncJobId"},
	},
	"dropbox.search_files": {
		Method: "POST",
		Path:   "/files/search_v2",
		Body:   []string{"query", "path", "maxResults", "fileStatus", "filenameOnly", "fileCategories", "fileExtensions", "orderBy", "includeHighlights"},
	},
	"dropbox.search_files_continue": {
		Method: "POST",
		Path:   "/files/search/continue_v2",
		Body:   []string{"cursor"},
	},
	"dropbox.upload_file": {
		Method: "POST",
		Path:   "/files/upload",
		Body:   []string{"path", "text", "contentBase64", "mimeType", "mode", "updateRev", "autorename", "clientModified", "mute", "strictConflict", "contentHash"},
	},
}

type DropboxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDropboxExecutor() *DropboxExecutor {
	return &DropboxExecutor{client: http.DefaultClient, baseURL: dropboxAPIBaseURL}
}

func (e *DropboxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := dropboxRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Dropbox")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range dropboxRequiredFields[req.ActionID] {
		if err := dropboxRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := dropboxRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := dropboxPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := dropboxPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	switch req.ActionID {
	case "dropbox.download_file", "dropbox.upload_file", "dropbox.get_shared_link_file":
		target = strings.TrimRight(strings.Replace(e.baseURL, "api.dropboxapi.com", "content.dropboxapi.com", 1), "/") + path
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := dropboxBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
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
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(dropboxStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Dropbox"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Dropbox"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func dropboxBuildBody(input map[string]any, route DropboxRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func dropboxRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func dropboxPathValue(input map[string]any, name string) (string, error) {
	if err := dropboxRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func dropboxStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
