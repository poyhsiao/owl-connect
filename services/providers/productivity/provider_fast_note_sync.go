package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type fastNoteSyncCredential struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseUrl"`
}

type fastNoteSyncExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
	upload              providers.TransitUploader
}

func NewFastNoteSyncExecutor(upload providers.TransitUploader) *fastNoteSyncExecutor {
	return &fastNoteSyncExecutor{
		client:              http.DefaultClient,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
		upload:              upload,
	}
}

var fastNoteSyncActions = map[string]bool{
	"fast_note_sync.get_current_user":    true,
	"fast_note_sync.list_vaults":         true,
	"fast_note_sync.get_vault":           true,
	"fast_note_sync.upsert_vault":        true,
	"fast_note_sync.delete_vault":        true,
	"fast_note_sync.list_notes":          true,
	"fast_note_sync.search_notes":        true,
	"fast_note_sync.get_note":            true,
	"fast_note_sync.upsert_note":         true,
	"fast_note_sync.delete_note":         true,
	"fast_note_sync.list_attachments":    true,
	"fast_note_sync.upload_attachment":   true,
	"fast_note_sync.download_attachment": true,
	"fast_note_sync.delete_attachment":   true,
}

var fastNoteSyncListFields = []string{"vault", "page", "pageSize", "isRecycle", "sortBy", "sortOrder"}

func (e *fastNoteSyncExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !fastNoteSyncActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	key, err := providers.ParseAPIKeyCredential(req.Credentials, "Fast Note Sync")
	if err != nil {
		return nil, err
	}
	var credential fastNoteSyncCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Fast Note Sync Connection credential must be JSON with apiKey and baseUrl.")
	}
	baseURL, err := e.normalizeBaseURL(credential.BaseURL)
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	endpoint := ""
	query := url.Values{}
	var body any
	var multipart *providers.MultipartBody
	accept := "application/json"

	switch req.ActionID {
	case "fast_note_sync.get_current_user":
		endpoint = "/user/info"
	case "fast_note_sync.list_vaults":
		endpoint = "/vault"
	case "fast_note_sync.get_vault":
		endpoint = "/vault/get"
		fastNoteSyncQuery(query, req.Input, []string{"id"})
	case "fast_note_sync.upsert_vault":
		method, endpoint = http.MethodPost, "/vault"
		body = fastNoteSyncCompact(req.Input, []string{"id", "vault"})
	case "fast_note_sync.delete_vault":
		method, endpoint = http.MethodDelete, "/vault"
		fastNoteSyncQuery(query, req.Input, []string{"id"})
	case "fast_note_sync.list_notes":
		endpoint = "/notes"
		fastNoteSyncQuery(query, req.Input, fastNoteSyncListFields)
	case "fast_note_sync.search_notes":
		field, err := providers.ProviderInputString(req.Input, "field")
		if err != nil {
			return nil, err
		}
		endpoint = "/notes"
		fastNoteSyncQuery(query, req.Input, fastNoteSyncListFields)
		fastNoteSyncQuery(query, req.Input, []string{"query"})
		if raw, ok := query["query"]; ok {
			query["keyword"] = raw
			delete(query, "query")
		}
		query.Set("searchMode", field)
		query.Set("searchContent", strconv.FormatBool(field == "content"))
	case "fast_note_sync.get_note":
		endpoint = "/note"
		fastNoteSyncQuery(query, req.Input, []string{"vault", "path", "isRecycle"})
	case "fast_note_sync.upsert_note":
		method, endpoint = http.MethodPost, "/note"
		body = fastNoteSyncCompact(req.Input, []string{"vault", "path", "content", "createOnly", "ctime", "mtime"})
	case "fast_note_sync.delete_note":
		method, endpoint = http.MethodDelete, "/note"
		fastNoteSyncQuery(query, req.Input, []string{"vault", "path"})
	case "fast_note_sync.list_attachments":
		endpoint = "/files"
		fastNoteSyncQuery(query, req.Input, append([]string{"keyword"}, fastNoteSyncListFields...))
	case "fast_note_sync.upload_attachment":
		method, endpoint = http.MethodPost, "/file"
		attachmentPath, err := providers.ProviderInputString(req.Input, "path")
		if err != nil {
			return nil, err
		}
		fileURL, err := providers.ProviderInputString(req.Input, "fileUrl")
		if err != nil {
			return nil, err
		}
		content, err := e.downloadSource(ctx, fileURL)
		if err != nil {
			return nil, err
		}
		mimeType := providers.ProviderOptionalString(req.Input, "mimeType")
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		parts := []providers.MultipartPart{
			{Name: "vault", Content: []byte(providers.ProviderOptionalString(req.Input, "vault"))},
			{Name: "path", Content: []byte(attachmentPath)},
			{Name: "file", FileName: path.Base(attachmentPath), ContentType: mimeType, Content: content},
		}
		for _, field := range []string{"ctime", "mtime"} {
			if value := providers.ProviderStringValue(req.Input[field]); value != "" {
				parts = append(parts, providers.MultipartPart{Name: field, Content: []byte(value)})
			}
		}
		multipart = &providers.MultipartBody{Parts: parts}
	case "fast_note_sync.download_attachment":
		endpoint = "/file"
		accept = "application/octet-stream"
		fastNoteSyncQuery(query, req.Input, []string{"vault", "path", "isRecycle"})
	case "fast_note_sync.delete_attachment":
		method, endpoint = http.MethodDelete, "/file"
		fastNoteSyncQuery(query, req.Input, []string{"vault", "path", "pathHash"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := baseURL + endpoint
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var responseHeader http.Header
	call := providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Multipart:      multipart,
		ResponseHeader: &responseHeader,
		Headers: map[string]string{
			"Authorization": "Bearer " + key,
			"accept":        accept,
		},
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, key)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, fastNoteSyncErrorMessage(raw)), key)
	}
	if req.ActionID == "fast_note_sync.download_attachment" {
		if e.upload == nil {
			return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
		}
		name := path.Base(providers.ProviderOptionalString(req.Input, "path"))
		if name == "" || name == "." || name == "/" {
			name = "attachment"
		}
		mimeType := strings.TrimSpace(strings.SplitN(responseHeader.Get("Content-Type"), ";", 2)[0])
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		record, err := e.upload(ctx, req.Token, name, raw, mimeType)
		if err != nil {
			return nil, err
		}
		return map[string]any{"attachment": map[string]any{
			"fileId":      strconv.FormatInt(record.ID, 10),
			"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes":   record.Size,
			"name":        record.Filename,
			"mimeType":    mimeType,
		}}, nil
	}

	object, err := providers.ProviderJSONObject(raw, "Fast Note Sync")
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Fast Note Sync returned invalid JSON."), key)
	}
	if object["status"] == false {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", fastNoteSyncErrorMessage(raw)), key)
	}
	if code, ok := providers.ProviderInteger(object["code"]); ok && (code == 0 || code >= 400) {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", fastNoteSyncErrorMessage(raw)), key)
	}

	action := strings.TrimPrefix(req.ActionID, "fast_note_sync.")
	switch action {
	case "get_current_user":
		return map[string]any{"user": object["data"]}, nil
	case "list_vaults":
		return map[string]any{"vaults": object["data"]}, nil
	case "get_vault", "upsert_vault":
		return map[string]any{"vault": object["data"]}, nil
	case "delete_vault":
		return map[string]any{"deleted": true}, nil
	case "list_notes", "search_notes", "list_attachments":
		items, _ := object["data"].([]any)
		if items == nil {
			items, _ = object["rows"].([]any)
		}
		if items == nil {
			items = []any{}
		}
		pagination, _ := object["pagination"].(map[string]any)
		label := "notes"
		if action == "list_attachments" {
			label = "attachments"
		}
		return map[string]any{label: items, "pagination": pagination}, nil
	case "get_note", "upsert_note":
		return map[string]any{"note": object["data"]}, nil
	case "delete_note":
		return map[string]any{"deleted": true, "note": object["data"]}, nil
	case "upload_attachment":
		return map[string]any{"attachment": object["data"]}, nil
	case "delete_attachment":
		return map[string]any{"deleted": true, "attachment": object["data"]}, nil
	default:
		return object, nil
	}
}

func (e *fastNoteSyncExecutor) normalizeBaseURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Fast Note Sync Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Fast Note Sync Connection baseUrl must be an absolute URL.")
	}
	if parsed.Scheme != "https" && !e.AllowPrivateNetwork {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Fast Note Sync Connection baseUrl must use HTTPS.")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Fast Note Sync Connection baseUrl must use HTTP or HTTPS.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Fast Note Sync Connection baseUrl must not contain credentials, a query, or a fragment.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Fast Note Sync Connection baseUrl must not target a private address.")
		}
	}
	trimmedPath := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(trimmedPath, "/api") {
		trimmedPath += "/api"
	}
	return parsed.Scheme + "://" + parsed.Host + trimmedPath, nil
}

func (e *fastNoteSyncExecutor) downloadSource(ctx context.Context, fileURL string) ([]byte, error) {
	parsed, err := url.Parse(fileURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be an absolute HTTP or HTTPS URL.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must not target a private address.")
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: fileURL,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, "Failed to download fileUrl.")
	}
	return raw, nil
}

func fastNoteSyncQuery(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		if value := providers.ProviderStringValue(input[field]); value != "" {
			query.Set(field, value)
		}
	}
}

func fastNoteSyncCompact(input map[string]any, fields []string) map[string]any {
	body := map[string]any{}
	for _, field := range fields {
		if value, present := input[field]; present && value != nil {
			body[field] = value
		}
	}
	return body
}

func fastNoteSyncErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"message", "msg", "error", "detail"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
