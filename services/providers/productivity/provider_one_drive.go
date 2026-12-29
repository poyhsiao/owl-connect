package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const onedriveAPIBaseURL = "https://graph.microsoft.com/v1.0"

type OneDriveRoute struct {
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

var onedriveRequiredFields = map[string][]string{
	"one_drive.create_folder":           []string{"name"},
	"one_drive.delete_item":             []string{"itemId"},
	"one_drive.download_file":           []string{"itemId"},
	"one_drive.download_file_by_path":   []string{"itemPath"},
	"one_drive.download_item_as_format": []string{"format"},
	"one_drive.get_drive":               nil,
	"one_drive.get_item":                nil,
	"one_drive.get_root":                nil,
	"one_drive.list_folder_children":    nil,
	"one_drive.list_item_permissions":   nil,
	"one_drive.search_items":            nil,
	"one_drive.update_file_content":     []string{"itemId"},
	"one_drive.update_item_metadata":    []string{"itemId"},
	"one_drive.upload_file":             nil,
}

var onedriveRoutes = map[string]OneDriveRoute{
	"one_drive.create_folder": {
		Method: "POST",
		Path:   "/me/drive/root/children",
	},
	"one_drive.delete_item": {
		Method: "DELETE",
		Path:   "/me/drive/root",
	},
	"one_drive.download_file": {
		Method: "GET",
		Path:   "/me/drive/root/content",
	},
	"one_drive.download_file_by_path": {
		Method: "GET",
		Path:   "/me/drive/root/content",
	},
	"one_drive.download_item_as_format": {
		Method: "GET",
		Path:   "/me/drive/root/content",
	},
	"one_drive.get_drive": {
		Method: "GET",
		Path:   "/me/drive",
	},
	"one_drive.get_item": {
		Method: "GET",
		Path:   "/me/drive/root",
	},
	"one_drive.get_root": {
		Method: "GET",
		Path:   "/me/drive/root",
	},
	"one_drive.list_folder_children": {
		Method: "GET",
		Path:   "/me/drive/root/children",
	},
	"one_drive.list_item_permissions": {
		Method: "GET",
		Path:   "/me/drive/root/permissions",
	},
	"one_drive.search_items": {
		Method: "GET",
		Path:   "/me/drive/root/search",
	},
	"one_drive.update_file_content": {
		Method: "PUT",
		Path:   "/me/drive/root/content",
	},
	"one_drive.update_item_metadata": {
		Method: "PATCH",
		Path:   "/me/drive/root",
	},
	"one_drive.upload_file": {
		Method: "PUT",
		Path:   "/me/drive/root/content",
	},
}

type OneDriveExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOneDriveExecutor() *OneDriveExecutor {
	return &OneDriveExecutor{client: http.DefaultClient, baseURL: onedriveAPIBaseURL}
}

func (e *OneDriveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := onedriveRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "OneDrive")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range onedriveRequiredFields[req.ActionID] {
		if err := onedriveRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := onedriveRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	resolved, err := onedriveResolvePath(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	path = "/" + strings.TrimLeft(resolved, "/")

	for _, key := range route.PathKeys {
		value, err := onedrivePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := onedrivePathValue(input, key)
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
	onedriveApplyQuery(req.ActionID, input, query)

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
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	if ifMatch := strings.TrimSpace(providers.ProviderStringValue(input["ifMatch"])); ifMatch != "" {
		headers["if-match"] = ifMatch
	}
	if ifNoneMatch := strings.TrimSpace(providers.ProviderStringValue(input["ifNoneMatch"])); ifNoneMatch != "" {
		headers["if-none-match"] = ifNoneMatch
	}
	body, err := onedriveBody(ctx, e.client, req.ActionID, input, target, headers)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	rawBody := ""
	if data, ok := body.([]byte); ok {
		rawBody = string(data)
		body = nil
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body, RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(onedriveStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "OneDrive"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "OneDrive"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}
	if record, ok := payload.(map[string]any); ok {
		if _, hasOK := record["ok"]; !hasOK {
			switch req.ActionID {
			case "one_drive.list_folder_children", "one_drive.list_item_permissions", "one_drive.search_items":
				items, _ := record["value"].([]any)
				nextLink, _ := record["@odata.nextLink"].(string)
				payload = map[string]any{"items": items, "nextLink": nextLink}
			case "one_drive.delete_item":
				itemID := strings.TrimSpace(providers.ProviderStringValue(input["itemId"]))
				payload = map[string]any{"itemId": itemID, "deleted": true}
			}
		}
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func onedriveBuildBody(input map[string]any, route OneDriveRoute, secret string) (any, error) {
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

func onedriveRequireField(input map[string]any, name string) error {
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

func onedrivePathValue(input map[string]any, name string) (string, error) {
	if err := onedriveRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func onedriveStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func onedriveDriveBase(input map[string]any) string {
	driveID := strings.TrimSpace(providers.ProviderStringValue(input["driveId"]))
	if driveID == "" || driveID == "me" {
		return "me/drive"
	}
	return "drives/" + providers.JSEncode(driveID)
}

func onedriveSafeSegment(segment, field string) (string, error) {
	if segment == "." || segment == ".." || strings.Contains(segment, "\\") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must not contain '.', '..', or backslash path segments.", field)
	}
	return providers.JSEncode(segment), nil
}

func onedrivePathSegments(value any, field string, flexible bool) ([]string, error) {
	trimmed := strings.TrimSpace(providers.ProviderStringValue(value))
	if trimmed == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	if trimmed == "/" {
		return nil, nil
	}
	if !flexible && !strings.HasPrefix(trimmed, "/") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must start with /.", field)
	}
	raw := strings.TrimPrefix(trimmed, "/")
	parts := strings.Split(raw, "/")
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not contain empty path segments.", field)
		}
		encoded, err := onedriveSafeSegment(part, field)
		if err != nil {
			return nil, err
		}
		segments = append(segments, encoded)
	}
	return segments, nil
}

func onedriveDrivePath(path any, input map[string]any, field string, flexible bool) (string, error) {
	segments, err := onedrivePathSegments(path, field, flexible)
	if err != nil {
		return "", err
	}
	if len(segments) == 0 {
		return onedriveDriveBase(input) + "/root", nil
	}
	return onedriveDriveBase(input) + "/root:/" + strings.Join(segments, "/") + ":", nil
}

func onedriveItemIDPath(input map[string]any, field string) (string, error) {
	itemID := strings.TrimSpace(providers.ProviderStringValue(input[field]))
	if itemID == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	encoded, err := onedriveSafeSegment(itemID, field)
	if err != nil {
		return "", err
	}
	return onedriveDriveBase(input) + "/items/" + encoded, nil
}

func onedriveItemPathFromInput(input map[string]any) (string, error) {
	if strings.TrimSpace(providers.ProviderStringValue(input["itemId"])) != "" {
		return onedriveItemIDPath(input, "itemId")
	}
	if path := input["itemPath"]; path != nil {
		return onedriveDrivePath(path, input, "itemPath", false)
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "itemId or itemPath is required.")
}

func onedriveChildrenPath(input map[string]any, idField, pathField string) (string, error) {
	if strings.TrimSpace(providers.ProviderStringValue(input[idField])) != "" {
		base, err := onedriveItemIDPath(input, idField)
		return base + "/children", err
	}
	if path := input[pathField]; path != nil {
		base, err := onedriveDrivePath(path, input, pathField, false)
		return base + "/children", err
	}
	return onedriveDriveBase(input) + "/root/children", nil
}

func onedriveEscapeOData(value string) string {
	value = strings.ReplaceAll(value, "'", "''")
	return providers.JSEncode(value)
}

func onedriveAllowNextLink(action, pathname string) bool {
	segments := strings.Split(strings.Trim(pathname, "/"), "/")
	if len(segments) > 0 && segments[0] == "v1.0" {
		segments = segments[1:]
	}
	if len(segments) < 2 {
		return false
	}
	driveBase := segments[0] == "me" && segments[1] == "drive" || segments[0] == "drives"
	if !driveBase {
		return false
	}
	switch action {
	case "one_drive.list_folder_children":
		return strings.HasSuffix(pathname, "/children")
	case "one_drive.list_item_permissions":
		return strings.HasSuffix(pathname, "/permissions")
	case "one_drive.search_items":
		return strings.Contains(pathname, "/search(")
	default:
		return false
	}
}

func onedriveResolvePath(action string, input map[string]any) (string, error) {
	if link := strings.TrimSpace(providers.ProviderStringValue(input["nextLink"])); link != "" {
		parsed, err := url.Parse(link)
		if err != nil || !onedriveAllowNextLink(action, parsed.Path) {
			return "", contract.Errorf(contract.ErrInvalidInput, "nextLink is invalid.")
		}
		return parsed.Path, nil
	}
	base := onedriveDriveBase(input)
	switch action {
	case "one_drive.get_drive":
		return base, nil
	case "one_drive.get_root":
		return base + "/root", nil
	case "one_drive.get_item":
		return onedriveItemPathFromInput(input)
	case "one_drive.list_folder_children":
		return onedriveChildrenPath(input, "folderItemId", "folderPath")
	case "one_drive.list_item_permissions":
		itemPath, err := onedriveItemPathFromInput(input)
		return itemPath + "/permissions", err
	case "one_drive.search_items":
		query := strings.TrimSpace(providers.ProviderStringValue(input["query"]))
		if query == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "query is required.")
		}
		return base + "/root/search(q='" + onedriveEscapeOData(query) + "')", nil
	case "one_drive.create_folder":
		return onedriveChildrenPath(input, "parentItemId", "parentPath")
	case "one_drive.delete_item", "one_drive.update_item_metadata", "one_drive.update_file_content":
		return onedriveItemIDPath(input, "itemId")
	case "one_drive.download_file":
		itemPath, err := onedriveItemIDPath(input, "itemId")
		return itemPath + "/content", err
	case "one_drive.download_file_by_path":
		itemPath, err := onedriveDrivePath(input["itemPath"], input, "itemPath", true)
		return itemPath + "/content", err
	case "one_drive.download_item_as_format":
		if strings.TrimSpace(providers.ProviderStringValue(input["itemId"])) != "" {
			itemPath, err := onedriveItemIDPath(input, "itemId")
			return itemPath + "/content", err
		}
		itemPath, err := onedriveDrivePath(input["pathAndFilename"], input, "pathAndFilename", true)
		return itemPath + "/content", err
	case "one_drive.upload_file":
		if folder := strings.TrimSpace(providers.ProviderStringValue(input["folder"])); folder != "" {
			if strings.HasPrefix(folder, "/") {
				folderPath, err := onedriveDrivePath(folder, input, "folder", false)
				return folderPath + ":/" + providers.JSEncode(strings.TrimSpace(providers.ProviderStringValue(input["name"]))) + ":/content", err
			}
			parentPath, err := onedriveSafeSegment(folder, "folder")
			return base + "/items/" + parentPath + ":/" + providers.JSEncode(strings.TrimSpace(providers.ProviderStringValue(input["name"]))) + ":/content", err
		}
		name := strings.TrimSpace(providers.ProviderStringValue(input["name"]))
		if name == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "name is required.")
		}
		encoded, err := onedriveSafeSegment(name, "name")
		return base + "/root:/" + encoded + ":/content", err
	default:
		return "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func onedriveApplyQuery(action string, input map[string]any, query url.Values) {
	link := strings.TrimSpace(providers.ProviderStringValue(input["nextLink"]))
	if link != "" {
		if parsed, err := url.Parse(link); err == nil && onedriveAllowNextLink(action, parsed.Path) {
			for k, values := range parsed.Query() {
				for _, value := range values {
					query.Add(k, value)
				}
			}
		}
		return
	}
	switch action {
	case "one_drive.download_file", "one_drive.download_item_as_format":
		if format := strings.TrimSpace(providers.ProviderStringValue(input["format"])); format != "" {
			query.Set("format", format)
		}
	}
	for _, field := range []string{"$select", "$expand"} {
		if items, ok := input[strings.TrimPrefix(field, "$")].([]any); ok && len(items) > 0 {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			query.Set(field, strings.Join(parts, ","))
		}
	}
	if top := providers.ProviderStringValue(input["top"]); top != "" {
		query.Set("$top", top)
	}
	if orderBy := strings.TrimSpace(providers.ProviderStringValue(input["orderBy"])); orderBy != "" {
		query.Set("$orderby", orderBy)
	}
}

func onedriveInlineContent(input map[string]any) ([]byte, string, error) {
	if encoded := strings.TrimSpace(providers.ProviderStringValue(input["contentBase64"])); encoded != "" {
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, "", contract.Errorf(contract.ErrInvalidInput, "contentBase64 is invalid.")
		}
		return data, strings.TrimSpace(providers.ProviderStringValue(input["mimeType"])), nil
	}
	if text, ok := input["text"].(string); ok {
		return []byte(text), strings.TrimSpace(providers.ProviderStringValue(input["mimeType"])), nil
	}
	if file, ok := input["file"].(map[string]any); ok {
		if encoded := strings.TrimSpace(providers.ProviderStringValue(file["contentBase64"])); encoded != "" {
			data, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return nil, "", contract.Errorf(contract.ErrInvalidInput, "file.contentBase64 is invalid.")
			}
			return data, strings.TrimSpace(providers.ProviderStringValue(file["mimeType"])), nil
		}
		if text, ok := file["text"].(string); ok {
			return []byte(text), strings.TrimSpace(providers.ProviderStringValue(file["mimeType"])), nil
		}
	}
	return nil, "", nil
}

func onedriveBody(ctx context.Context, client *http.Client, action string, input map[string]any, target string, headers map[string]string) (any, error) {
	switch action {
	case "one_drive.create_folder":
		name := strings.TrimSpace(providers.ProviderStringValue(input["name"]))
		if name == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "name is required.")
		}
		conflict := strings.TrimSpace(providers.ProviderStringValue(input["conflictBehavior"]))
		if conflict == "" {
			conflict = "rename"
		}
		return map[string]any{"name": name, "folder": map[string]any{}, "@microsoft.graph.conflictBehavior": conflict}, nil
	case "one_drive.update_item_metadata":
		payload := map[string]any{}
		for _, key := range []string{"name", "description", "fileSystemInfo"} {
			if value, ok := input[key]; ok && value != nil {
				payload[key] = value
			}
		}
		if parent := strings.TrimSpace(providers.ProviderStringValue(input["parentItemId"])); parent != "" {
			payload["parentReference"] = map[string]any{"id": parent}
		}
		if len(payload) == 0 {
			return nil, nil
		}
		return payload, nil
	case "one_drive.upload_file", "one_drive.update_file_content":
		data, mimeType, err := onedriveInlineContent(input)
		if err != nil {
			return nil, err
		}
		if action == "one_drive.update_file_content" {
			if size, ok := providers.ProviderInteger(input["fileSize"]); ok && int64(len(data)) != int64(size) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "fileSize must match the uploaded byte length.")
			}
		}
		headers["content-type"] = mimeType
		if mimeType == "" {
			headers["content-type"] = "application/octet-stream"
		}
		if len(data) <= 4<<20 {
			return data, nil
		}
		return onedriveUploadSession(ctx, client, input, data, target, headers)
	default:
		return nil, nil
	}
}

func onedriveUploadSession(ctx context.Context, client *http.Client, input map[string]any, data []byte, target string, headers map[string]string) (any, error) {
	item := map[string]any{}
	if conflict := strings.TrimSpace(providers.ProviderStringValue(input["conflictBehavior"])); conflict != "" {
		item["@microsoft.graph.conflictBehavior"] = conflict
	}
	if name := strings.TrimSpace(providers.ProviderStringValue(input["name"])); name != "" {
		item["name"] = name
	}
	if description := strings.TrimSpace(providers.ProviderStringValue(input["description"])); description != "" {
		item["description"] = description
	}
	if fileSize, ok := providers.ProviderInteger(input["fileSize"]); ok && fileSize > 0 {
		item["fileSize"] = fileSize
	}
	if fileSystemInfo, ok := input["fileSystemInfo"]; ok {
		item["fileSystemInfo"] = fileSystemInfo
	}
	itemHeaders := map[string]string{"accept": "application/json", "content-type": "application/json"}
	for _, key := range []string{"if-match", "if-none-match"} {
		if value := headers[key]; value != "" {
			itemHeaders[key] = value
		}
	}
	sessionURL := strings.TrimSuffix(target, "/content") + "/createUploadSession"
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost, URL: sessionURL, Headers: itemHeaders, Body: map[string]any{"item": item},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description"))
	}
	parsed, _ := providers.ProviderJSONValue(raw)
	record, _ := parsed.(map[string]any)
	uploadURL, _ := record["uploadUrl"].(string)
	if uploadURL == "" {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "OneDrive returned an upload session without uploadUrl.")
	}
	chunkHeaders := map[string]string{
		"content-type":  "application/octet-stream",
		"content-range": fmt.Sprintf("bytes 0-%d/%d", len(data)-1, len(data)),
	}
	_, chunkStatus, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPut, URL: uploadURL, Headers: chunkHeaders, RawBody: string(data),
	})
	if err != nil {
		return nil, err
	}
	if chunkStatus < 200 || chunkStatus >= 300 {
		return nil, providers.ProviderStatusError(chunkStatus, "OneDrive upload session failed.")
	}
	return map[string]any{}, nil
}
