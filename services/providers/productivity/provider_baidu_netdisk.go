package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const (
	baiduNetdiskAPIBaseURL  = "https://pan.baidu.com"
	baiduNetdiskMCPEndpoint = "https://mcp-pan.baidu.com/sse"
)

var baiduNetdiskListTools = map[string]string{
	"all":      "file_list",
	"document": "file_doc_list",
	"image":    "file_image_list",
	"video":    "file_video_list",
}

var baiduNetdiskRequired = map[string][]string{
	"baidu_netdisk.copy":                  {"sourcePath", "destinationDirectoryPath"},
	"baidu_netdisk.create_folder":         {"path"},
	"baidu_netdisk.create_share_link":     {"fileIds", "accessCode"},
	"baidu_netdisk.download_file":         {"fsId"},
	"baidu_netdisk.move":                  {"sourcePath", "destinationDirectoryPath"},
	"baidu_netdisk.rename":                {"sourcePath", "newName"},
	"baidu_netdisk.search_files":          {"query"},
	"baidu_netdisk.semantic_search_files": {"query"},
}

type baiduNetdiskExecutor struct {
	client      *http.Client
	baseURL     string
	mcpEndpoint string
}

func NewBaiduNetdiskExecutor() *baiduNetdiskExecutor {
	return &baiduNetdiskExecutor{
		client:      http.DefaultClient,
		baseURL:     baiduNetdiskAPIBaseURL,
		mcpEndpoint: baiduNetdiskMCPEndpoint,
	}
}

func (e *baiduNetdiskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, _, _, err := providers.ProviderOAuthCredential(req.Credentials, "Baidu Netdisk")
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "baidu_netdisk.")
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range baiduNetdiskRequired[req.ActionID] {
		if _, err := providers.ProviderInputString(input, field); err != nil {
			return nil, err
		}
	}
	if err := baiduNetdiskValidateInput(action, input); err != nil {
		return nil, err
	}

	var out any
	switch action {
	case "get_current_account", "get_quota", "create_folder", "download_file":
		out, err = e.callREST(ctx, secret, action, input)
	default:
		out, err = e.callMCP(ctx, secret, action, input)
	}
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return out, nil
}

func baiduNetdiskValidateInput(action string, input map[string]any) error {
	for _, field := range []string{"path", "sourcePath", "destinationPath", "destinationDirectoryPath"} {
		value, ok := input[field]
		if !ok || value == nil {
			continue
		}
		text, ok := value.(string)
		if !ok || !baiduNetdiskAbsolutePath(text, action == "list_files" || action == "search_files" || action == "semantic_search_files") {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be an absolute Baidu Netdisk path without traversal.", field)
		}
	}
	if value, ok := input["newName"]; ok && value != nil {
		text, ok := value.(string)
		if !ok || text == "" || text == "." || text == ".." || strings.ContainsAny(text, "/\\\x00") {
			return contract.Errorf(contract.ErrInvalidInput, "newName must be one non-empty name without path separators.")
		}
	}
	if action == "upload_file_from_url" {
		fileURL, _ := input["fileUrl"].(string)
		parsed, err := url.Parse(fileURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return contract.Errorf(contract.ErrInvalidInput, "fileUrl must use HTTP or HTTPS.")
		}
	}
	if action == "list_files" {
		listType := baiduNetdiskString(input, "type", "all")
		if _, ok := baiduNetdiskListTools[listType]; !ok {
			return contract.Errorf(contract.ErrInvalidInput, "invalid baidu_netdisk list type.")
		}
	}
	return nil
}

func baiduNetdiskAbsolutePath(value string, allowRoot bool) bool {
	if value == "/" {
		return allowRoot
	}
	if !strings.HasPrefix(value, "/") || strings.HasSuffix(value, "/") || strings.ContainsAny(value, "\\\x00") {
		return false
	}
	for _, segment := range strings.Split(value[1:], "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func (e *baiduNetdiskExecutor) callREST(ctx context.Context, secret, action string, input map[string]any) (any, error) {
	var method, endpoint string
	query := url.Values{}
	form := url.Values{}
	switch action {
	case "get_current_account":
		endpoint = "/rest/2.0/xpan/nas"
		query.Set("method", "uinfo")
		query.Set("vip_version", "v2")
	case "get_quota":
		endpoint = "/api/quota"
		query.Set("checkfree", "1")
		query.Set("checkexpire", "1")
	case "create_folder":
		method = http.MethodPost
		endpoint = "/rest/2.0/xpan/file"
		query.Set("method", "create")
		form.Set("path", baiduNetdiskString(input, "path", ""))
		form.Set("isdir", "1")
		rtype := "0"
		if input["conflictStrategy"] == "rename" {
			rtype = "1"
		}
		form.Set("rtype", rtype)
	case "download_file":
		fsID := baiduNetdiskString(input, "fsId", "")
		if _, err := strconv.ParseUint(fsID, 10, 64); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fsId must be a decimal string.")
		}
		endpoint = "/rest/2.0/xpan/multimedia"
		query.Set("method", "filemetas")
		query.Set("dlink", "1")
		query.Set("fsids", "["+fsID+"]")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action baidu_netdisk.%s is not supported.", action)
	}
	if method == "" {
		method = http.MethodGet
	}
	target := strings.TrimRight(e.baseURL, "/") + endpoint + "?" + query.Encode()
	headers := map[string]string{"authorization": "Bearer " + secret, "accept": "application/json"}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if len(form) > 0 {
		call.Form = form
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	if errno, hasErrno := baiduNetdiskErrno(payload); hasErrno && errno != 0 {
		return nil, baiduNetdiskStatusError(status, errno, baiduNetdiskString(record, "error_msg", ""))
	}
	if status < 200 || status >= 300 {
		return nil, baiduNetdiskStatusError(status, 0, providers.ProviderJSONErrorMessage(raw, "error_msg", "error_description", "message"))
	}
	if parseErr != nil || record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "baidu_netdisk returned invalid JSON.")
	}

	switch action {
	case "get_current_account":
		accountID := baiduNetdiskID(record["uk"])
		label := baiduNetdiskString(record, "netdisk_name", "")
		if label == "" {
			label = baiduNetdiskString(record, "baidu_name", "")
		}
		if label == "" {
			label = accountID
		}
		return map[string]any{
			"accountId": accountID, "accountLabel": label,
			"avatarUrl":  baiduNetdiskString(record, "avatar_url", ""),
			"membership": baiduNetdiskString(record, "vip_type", ""),
		}, nil
	case "get_quota":
		total := baiduNetdiskInt(record["total"])
		used := baiduNetdiskInt(record["used"])
		remaining := total - used
		if remaining < 0 {
			remaining = 0
		}
		return map[string]any{
			"totalBytes": total, "usedBytes": used, "remainingBytes": remaining,
			"freeQuotaBytes": baiduNetdiskInt(record["free"]), "expiresWithinSevenDays": record["expire"] == true,
		}, nil
	case "create_folder":
		createdPath := baiduNetdiskString(record, "path", "")
		if createdPath == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "baidu_netdisk create response is missing path.")
		}
		return map[string]any{
			"id": baiduNetdiskID(record["fs_id"]), "name": path.Base(createdPath), "path": createdPath,
			"kind": "folder", "category": nil, "sizeBytes": nil, "createdAt": nil, "modifiedAt": nil, "cloudMd5": nil,
		}, nil
	case "download_file":
		list, _ := record["list"].([]any)
		if len(list) != 1 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "baidu_netdisk download metadata is missing the requested file.")
		}
		item, _ := list[0].(map[string]any)
		if item == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "baidu_netdisk download metadata is malformed.")
		}
		if baiduNetdiskID(item["fs_id"]) != baiduNetdiskString(input, "fsId", "") {
			return nil, contract.Errorf(contract.ErrProviderRequest, "baidu_netdisk returned metadata for a different file.")
		}
		downloadURL := baiduNetdiskString(item, "dlink", "")
		if parsed, err := url.Parse(downloadURL); err == nil {
			parsed.RawQuery = ""
			parsed.Fragment = ""
			downloadURL = parsed.String()
		}
		return map[string]any{
			"fileId": baiduNetdiskID(item["fs_id"]), "name": baiduNetdiskString(item, "filename", ""),
			"sizeBytes": baiduNetdiskInt(item["size"]), "downloadUrl": downloadURL,
		}, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action baidu_netdisk.%s is not supported.", action)
}

func (e *baiduNetdiskExecutor) callMCP(ctx context.Context, secret, action string, input map[string]any) (any, error) {
	toolName, args, err := baiduNetdiskMCPRequest(action, input)
	if err != nil {
		return nil, err
	}
	origin, _ := url.Parse(e.mcpEndpoint)
	httpClient := providers.ProviderHTTPClient(ctx, &http.Client{Transport: baiduNetdiskAuthTransport{
		base:   http.DefaultTransport,
		token:  secret,
		origin: origin,
	}})
	transport := &mcp.SSEClientTransport{Endpoint: e.mcpEndpoint, HTTPClient: httpClient}
	client := mcp.NewClient(&mcp.Implementation{Name: "owl-connect", Version: "1.0"}, nil)
	connectCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	session, err := client.Connect(connectCtx, transport, nil)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "baidu_netdisk MCP request failed: %s.", err)
	}
	defer func() { _ = session.Close() }()

	callCtx, callCancel := context.WithTimeout(ctx, 60*time.Second)
	defer callCancel()
	result, err := session.CallTool(callCtx, &mcp.CallToolParams{Name: toolName, Arguments: args})
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "baidu_netdisk MCP request failed: %s.", err)
	}
	var payload map[string]any
	if result.StructuredContent != nil {
		payload, _ = result.StructuredContent.(map[string]any)
	}
	if payload == nil {
		for _, content := range result.Content {
			if text, ok := content.(*mcp.TextContent); ok {
				var decoded any
				if err := json.Unmarshal([]byte(strings.TrimSpace(text.Text)), &decoded); err == nil {
					payload, _ = decoded.(map[string]any)
				}
				break
			}
		}
	}
	if result.IsError {
		return nil, providers.MCPToolError("Baidu Netdisk MCP", toolName, result)
	}
	if errno, ok := baiduNetdiskErrno(payload); ok && errno != 0 {
		return nil, baiduNetdiskStatusError(http.StatusOK, errno, baiduNetdiskString(payload, "error_msg", ""))
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func baiduNetdiskMCPRequest(action string, input map[string]any) (string, map[string]any, error) {
	page := baiduNetdiskInt(input["page"])
	if page <= 0 {
		page = 1
	}
	filePath := baiduNetdiskString(input, "path", "/")
	args := map[string]any{}
	switch action {
	case "list_files":
		tool := baiduNetdiskListTools[baiduNetdiskString(input, "type", "all")]
		return tool, map[string]any{"dir": filePath, "page": page}, nil
	case "search_files":
		pageSize := baiduNetdiskInt(input["pageSize"])
		if pageSize <= 0 {
			pageSize = 20
		}
		return "file_keyword_search", map[string]any{
			"dir": filePath, "key": baiduNetdiskString(input, "query", ""),
			"num": strconv.FormatInt(pageSize, 10), "page": strconv.FormatInt(page, 10),
		}, nil
	case "semantic_search_files":
		limit := baiduNetdiskInt(input["limit"])
		if limit <= 0 {
			limit = 20
		}
		return "file_semantics_search", map[string]any{
			"dir": filePath, "query": baiduNetdiskString(input, "query", ""),
			"num": limit, "stream": 0,
		}, nil
	case "upload_file_from_url":
		destination := baiduNetdiskString(input, "destinationPath", "")
		return "file_upload_by_url", map[string]any{
			"dir": path.Dir(destination), "filename": path.Base(destination), "url": baiduNetdiskString(input, "fileUrl", ""),
		}, nil
	case "create_text_file":
		destination := baiduNetdiskString(input, "path", "")
		return "file_upload_by_content", map[string]any{
			"content": baiduNetdiskString(input, "content", ""),
			"dir":     path.Dir(destination), "filename": path.Base(destination),
		}, nil
	case "create_share_link":
		periodDays := baiduNetdiskInt(input["periodDays"])
		if periodDays <= 0 {
			periodDays = 7
		}
		fileIDs, err := json.Marshal(input["fileIds"])
		if err != nil {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "fileIds must be JSON-serializable.")
		}
		return "file_sharelink_set", map[string]any{
			"fsid_list": string(fileIDs), "period": periodDays, "pwd": baiduNetdiskString(input, "accessCode", ""),
		}, nil
	case "copy", "move", "rename":
		source := baiduNetdiskString(input, "sourcePath", "")
		item := map[string]any{"path": source}
		if action != "rename" {
			item["dest"] = baiduNetdiskString(input, "destinationDirectoryPath", "")
			if name := baiduNetdiskString(input, "newName", ""); name != "" {
				item["newname"] = name
			}
		} else {
			item["newname"] = baiduNetdiskString(input, "newName", "")
		}
		fileList, err := json.Marshal([]any{item})
		if err != nil {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "input must be JSON-serializable.")
		}
		toolName := "file_move"
		if action == "copy" {
			toolName = "file_copy"
		} else if action == "rename" {
			toolName = "file_rename"
		}
		ondup := "0"
		if input["conflictStrategy"] == "rename" {
			ondup = "1"
		}
		return toolName, map[string]any{"async": 0, "filelist": string(fileList), "ondup": ondup}, nil
	default:
		return "", args, contract.Errorf(contract.ErrActionNotFound, "Action baidu_netdisk.%s is not supported.", action)
	}
}

func baiduNetdiskString(input map[string]any, field, fallback string) string {
	value, _ := input[field].(string)
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func baiduNetdiskInt(value any) int64 {
	switch typed := value.(type) {
	case float64:
		return int64(typed)
	case int:
		return int64(typed)
	case int64:
		return typed
	case json.Number:
		number, _ := typed.Int64()
		return number
	case string:
		number, _ := strconv.ParseInt(typed, 10, 64)
		return number
	}
	return 0
}

func baiduNetdiskID(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	}
	return ""
}

func baiduNetdiskErrno(value any) (int64, bool) {
	record, ok := value.(map[string]any)
	if !ok {
		return 0, false
	}
	for _, key := range []string{"errno", "error_no", "error_code"} {
		if raw, exists := record[key]; exists && raw != nil && raw != float64(0) {
			return baiduNetdiskInt(raw), true
		}
	}
	return 0, false
}

type baiduNetdiskAuthTransport struct {
	base   http.RoundTripper
	token  string
	origin *url.URL
}

func (t baiduNetdiskAuthTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	if t.origin != nil && strings.EqualFold(request.URL.Scheme, t.origin.Scheme) &&
		strings.EqualFold(request.URL.Host, t.origin.Host) {
		clone.Header.Set("authorization", "Bearer "+t.token)
	}
	return t.base.RoundTrip(clone)
}

func baiduNetdiskStatusError(status int, errno int64, message string) error {
	if message == "" {
		message = "baidu_netdisk request failed"
	}
	if status == http.StatusTooManyRequests || errno == 127009 || errno == 127306 {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || errno == -101 ||
		(errno >= 127000 && errno <= 127004) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 || errno != 0 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
