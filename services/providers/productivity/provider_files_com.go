package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const filesComDefaultBaseURL = "https://{subdomain}.files.com/api/rest/v1"

type filesComExecutor struct {
	client               *http.Client
	baseURL              string
	upload               providers.TransitUploader
	allowPrivateDownload bool
}

func NewFilesComExecutor(upload providers.TransitUploader) *filesComExecutor {
	return &filesComExecutor{client: http.DefaultClient, baseURL: filesComDefaultBaseURL, upload: upload}
}

func (e *filesComExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey    string `json:"apiKey"`
		Subdomain string `json:"subdomain"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Files.com Connection credential must be JSON with apiKey and subdomain.")
	}
	subdomain := strings.ToLower(strings.TrimSpace(credential.Subdomain))
	if subdomain == "" || strings.ContainsAny(subdomain, "/.") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "subdomain must be a Files.com site subdomain.")
	}
	secret := credential.APIKey
	baseURL := strings.ReplaceAll(strings.TrimRight(e.baseURL, "/"), "{subdomain}", subdomain)

	if req.ActionID == "files_com.download_file" {
		return e.downloadFile(ctx, req, baseURL, secret)
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any
	wrapper := ""
	list := false

	switch req.ActionID {
	case "files_com.list_folder":
		remotePath, err := providers.ProviderInputString(req.Input, "path")
		if err != nil {
			return nil, err
		}
		path = "/folders/" + filesComEncodePath(remotePath) + ".json"
		list = true
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		if perPage, ok, err := providers.ProviderOptionalInt(req.Input, "perPage"); err != nil {
			return nil, err
		} else if ok {
			query.Set("per_page", strconv.Itoa(perPage))
		}
	case "files_com.get_file":
		remotePath, err := providers.ProviderInputString(req.Input, "path")
		if err != nil {
			return nil, err
		}
		path, wrapper = "/files/"+filesComEncodePath(remotePath)+".json", "file"
	case "files_com.create_folder":
		remotePath, err := providers.ProviderInputString(req.Input, "path")
		if err != nil {
			return nil, err
		}
		method, path, wrapper = http.MethodPost, "/folders/"+filesComEncodePath(remotePath)+".json", "file"
		if value, ok := req.Input["mkdirParents"]; ok && value != nil {
			flag, isBool := value.(bool)
			if !isBool {
				return nil, contract.Errorf(contract.ErrInvalidInput, "mkdirParents must be a boolean.")
			}
			body = map[string]any{"mkdir_parents": flag}
		}
	case "files_com.update_metadata":
		remotePath, err := providers.ProviderInputString(req.Input, "path")
		if err != nil {
			return nil, err
		}
		metadata := map[string]any{}
		if raw, ok := req.Input["customMetadata"].(map[string]any); ok {
			metadata = raw
		} else if req.Input["customMetadata"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "customMetadata must be an object.")
		}
		method, path, wrapper = http.MethodPatch, "/files/"+filesComEncodePath(remotePath)+".json", "file"
		body = map[string]any{"custom_metadata": metadata}
	case "files_com.delete_file":
		remotePath, err := providers.ProviderInputString(req.Input, "path")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/files/"+filesComEncodePath(remotePath)+".json"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"x-filesapi-key": secret, "Content-Type": "application/json"},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(filesComErrorMessage(value), secret))
	}
	if req.ActionID == "files_com.delete_file" {
		return map[string]any{"deleted": true, "path": providers.ProviderOptionalString(req.Input, "path"), "raw": value}, nil
	}
	if list {
		page, _, _ := providers.ProviderOptionalInt(req.Input, "page")
		if page == 0 {
			page = 1
		}
		perPage, _, _ := providers.ProviderOptionalInt(req.Input, "perPage")
		if perPage == 0 {
			perPage = 100
		}
		items := []any{}
		if record, ok := value.(map[string]any); ok {
			if entries, ok := record["entries"].([]any); ok {
				items = entries
			}
		} else if entries, ok := value.([]any); ok {
			items = entries
		}
		return map[string]any{"items": items, "page": page, "perPage": perPage, "raw": value}, nil
	}

	return map[string]any{wrapper: value}, nil
}

func (e *filesComExecutor) downloadFile(ctx context.Context, req contract.ExecuteRequest, baseURL, secret string) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "files_com download_file requires local transit file storage.")
	}
	remotePath, err := providers.ProviderInputString(req.Input, "path")
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     baseURL + "/files/" + filesComEncodePath(remotePath) + ".json",
		Headers: map[string]string{"x-filesapi-key": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	metadata, err := providers.ProviderJSONObject(raw, "Files.com")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(filesComErrorMessage(metadata), secret))
	}
	if metadata["type"] != "file" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "files_com download_file requires a file path.")
	}
	resolvedPath := remotePath
	if value, ok := metadata["path"].(string); ok && value != "" {
		resolvedPath = value
	}
	name := filesComFileName(metadata["display_name"], resolvedPath)
	if size, ok, err := providers.ProviderOptionalInt(metadata, "size"); err != nil {
		return nil, err
	} else if ok && size > providers.ProviderMaxResponseBytes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Files.com file exceeds local transit limit.")
	}
	downloadURI, err := providers.ProviderInputString(metadata, "download_uri")
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Files.com download_uri is missing.")
	}
	parsed, err := url.Parse(downloadURI)
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		(parsed.Scheme != "https" && !(e.allowPrivateDownload && parsed.Scheme == "http")) {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "files_com returned an untrusted download URL.")
	}
	if !e.allowPrivateDownload {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "files_com returned an untrusted download URL.")
		}
	}
	if fileName := providers.ProviderOptionalString(req.Input, "fileName"); fileName != "" {
		name = fileName
	}

	raw, downloadStatus, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              parsed.String(),
		MaxResponseBytes: providers.ProviderMaxResponseBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if downloadStatus < 200 || downloadStatus >= 300 {
		return nil, providers.ProviderStatusError(downloadStatus, "Files.com download failed.")
	}
	mimeType := "application/octet-stream"
	if value, ok := metadata["mime_type"].(string); ok && value != "" {
		mimeType = value
	}
	file, err := e.upload(ctx, req.Token, name, raw, mimeType)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"fileId":    resolvedPath,
		"name":      name,
		"mimeType":  mimeType,
		"sizeBytes": len(raw),
		"file":      file,
	}, nil
}

func filesComEncodePath(path string) string {
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, segment := range segments {
		segments[i] = providers.JSEncode(segment)
	}

	return strings.Join(segments, "/")
}

func filesComFileName(displayName any, remotePath string) string {
	if name, ok := displayName.(string); ok && name != "" {
		return name
	}
	segments := strings.Split(remotePath, "/")
	for i := len(segments) - 1; i >= 0; i-- {
		if segments[i] != "" {
			return segments[i]
		}
	}

	return "files-com-file"
}

func filesComErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "error_message", "title"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}
