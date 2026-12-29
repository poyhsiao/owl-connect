package productivity

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const iyunbiaoMaxUploadBytes = 64 << 20

type iyunbiaoCredential struct {
	InstanceURL string `json:"instanceUrl"`
	SpaceID     string `json:"spaceId"`
	AppName     string `json:"appName"`
	AppKey      string `json:"appKey"`
	Account     string `json:"account"`
	Password    string `json:"password"`
}

type iyunbiaoExecutor struct {
	client      *http.Client
	baseURL     string
	readTransit providers.TransitReader
	upload      providers.TransitUploader
}

func NewIyunbiaoExecutor(readTransit providers.TransitReader, upload providers.TransitUploader) *iyunbiaoExecutor {
	return &iyunbiaoExecutor{client: http.DefaultClient, readTransit: readTransit, upload: upload}
}

func (e *iyunbiaoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential iyunbiaoCredential
	if err := readJSONCredential(req.Credentials, &credential, "iyunbiao"); err != nil {
		return nil, err
	}
	credential.InstanceURL = strings.TrimSpace(credential.InstanceURL)
	credential.SpaceID = strings.TrimSpace(credential.SpaceID)
	credential.AppName = strings.TrimSpace(credential.AppName)
	credential.AppKey = strings.TrimSpace(credential.AppKey)
	credential.Account = strings.TrimSpace(credential.Account)
	if credential.AppName == "" || credential.AppKey == "" || credential.Account == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "iyunbiao needs appName, appKey and account.")
	}
	if credential.SpaceID == "" || strings.Trim(credential.SpaceID, "0123456789") != "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "spaceId must contain only digits.")
	}
	parsed, err := url.Parse(credential.InstanceURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl must be an HTTP or HTTPS server origin without a path.")
	}
	if !providers.AllowPrivateNetwork() {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl must resolve to a public address.")
		}
	}
	baseURL := strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/") + "/" + credential.SpaceID + "/openapi/1.0"
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	// Login before every action, matching the upstream runtime, so sessions are short-lived.
	password := ""
	if credential.Password != "" {
		password = iyunbiaoMD5(credential.Password)
	}
	loginJSON, err := json.Marshal(map[string]any{"account": credential.Account, "password": password})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "iyunbiao login payload is invalid.")
	}
	loginRaw, loginStatus, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     baseURL + "/login",
		Form:    url.Values{"loginJson": {string(loginJSON)}},
		Headers: iyunbiaoHeaders(credential, ""),
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AppKey, credential.Password)
	}
	loginPayload, err := iyunbiaoJSON(loginRaw, loginStatus)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AppKey, credential.Password)
	}
	token := providers.ProviderOptionalString(loginPayload.(map[string]any), "token")
	if token == "" {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Yunbiao login response is missing token."), credential.AppKey, credential.Password)
	}
	headers := iyunbiaoHeaders(credential, token)
	input := req.Input
	call := func(path string, form url.Values, multipart *providers.MultipartBody) (any, error) {
		request := providers.ProviderCall{Method: http.MethodGet, URL: baseURL + path, Headers: headers}
		if form != nil {
			request.Method = http.MethodPost
			request.Form = form
		}
		if multipart != nil {
			request.Method = http.MethodPost
			request.Multipart = multipart
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, request)
		if err != nil {
			return nil, providers.ProviderRedactAll(err, credential.AppKey, credential.Password)
		}
		payload, err := iyunbiaoJSON(raw, status)
		return payload, providers.ProviderRedactAll(err, credential.AppKey, credential.Password, token)
	}
	formJSON := func(key string, value any) url.Values {
		encoded, _ := json.Marshal(value)
		return url.Values{key: {string(encoded)}}
	}
	segment := func(name string) (string, error) {
		value, err := providers.ProviderInputString(input, name)
		if err != nil {
			return "", err
		}
		if value == "." || value == ".." || strings.ContainsAny(value, "/\\%?#\x00") {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a single path segment.", name)
		}
		return providers.JSEncode(value), nil
	}
	template := ""
	if _, ok := input["templateName"]; ok {
		template, err = segment("templateName")
		if err != nil {
			return nil, err
		}
	}
	var interfaceName, detailTable string
	if _, ok := input["interfaceName"]; ok {
		interfaceName, err = segment("interfaceName")
		if err != nil {
			return nil, err
		}
	}
	if _, ok := input["detailTableName"]; ok {
		detailTable, err = segment("detailTableName")
		if err != nil {
			return nil, err
		}
	}
	action := strings.TrimPrefix(req.ActionID, "iyunbiao.")
	switch action {
	case "list_users":
		if input["query"] != nil {
			return call("/users", formJSON("formJson", input["query"]), nil)
		}
		return call("/users", nil, nil)
	case "list_roles":
		if input["query"] != nil {
			return call("/roles", formJSON("formJson", input["query"]), nil)
		}
		return call("/roles", nil, nil)
	case "get_user":
		objectID, err := providers.ProviderInputString(input, "objectId")
		if err != nil {
			return nil, err
		}
		payload, err := call("/users/"+providers.JSEncode(objectID), nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": payload}, nil
	case "get_role":
		objectID, err := providers.ProviderInputString(input, "objectId")
		if err != nil {
			return nil, err
		}
		payload, err := call("/roles/"+providers.JSEncode(objectID), nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"role": payload}, nil
	case "save_user":
		user, ok := input["user"].(map[string]any)
		if !ok || len(user) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "user must be an object.")
		}
		objectID := providers.ProviderStringOrEmpty(user["objectId"])
		formID := providers.ProviderStringOrEmpty(user["formId"])
		if objectID != "" && formID != "" && objectID != formID {
			return nil, contract.Errorf(contract.ErrInvalidInput, "user.objectId and user.formId must identify the same user.")
		}
		if password, ok := user["password"]; ok && password != nil {
			text, ok := password.(string)
			if !ok || len(text) != 32 || strings.Trim(text, "0123456789abcdefABCDEF") != "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "user.password must be an MD5 hexadecimal digest.")
			}
		}
		id := objectID
		if id == "" {
			id = formID
		}
		if id == "" {
			id = "0"
		}
		payload, err := call("/users/"+providers.JSEncode(id), formJSON("formJson", user), nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": payload}, nil
	case "save_role":
		role, ok := input["role"].(map[string]any)
		if !ok || len(role) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "role must be an object.")
		}
		id := providers.ProviderStringOrEmpty(role["objectId"])
		if id == "" {
			id = "0"
		}
		payload, err := call("/roles/"+providers.JSEncode(id), formJSON("formJson", role), nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"role": payload}, nil
	case "list_templates":
		return call("/templateNameList", nil, nil)
	case "get_template_structure":
		return call("/"+template+"/structure", nil, nil)
	case "get_form":
		objectID, err := providers.ProviderInputString(input, "objectId")
		if err != nil {
			return nil, err
		}
		payload, err := call("/"+template+"/"+providers.JSEncode(objectID), nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"form": payload}, nil
	case "query_forms":
		query := input["query"]
		if query == nil {
			query = map[string]any{}
		}
		return call("/"+template, formJSON("formJson", query), nil)
	case "save_form":
		payload, err := call("/"+template+"/new", formJSON("formJson", input["form"]), nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"form": payload}, nil
	case "batch_save_forms":
		return call("/"+template+"/batchForm", formJSON("formJson", input["forms"]), nil)
	case "query_detail_rows":
		query := input["query"]
		if query == nil {
			query = map[string]any{}
		}
		return call("/"+template+"/"+detailTable+"/queryDetail", formJSON("queryParams", query), nil)
	case "query_template_interface":
		query := input["query"]
		if query == nil {
			query = map[string]any{}
		}
		payload, err := call("/"+template+"/"+interfaceName+"/query", formJSON("queryParams", query), nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": payload}, nil
	case "query_global_interface":
		query := input["query"]
		if query == nil {
			query = map[string]any{}
		}
		payload, err := call("/global/"+interfaceName+"/query", formJSON("queryParams", query), nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": payload}, nil
	case "upload_cloud_file", "upload_attachment":
		return e.uploadFile(ctx, req, input, template, credential, headers, baseURL, action == "upload_cloud_file")
	case "download_cloud_file", "download_attachment":
		return e.downloadFile(ctx, req, input, template, credential, headers, baseURL, action == "download_cloud_file")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *iyunbiaoExecutor) uploadFile(ctx context.Context, req contract.ExecuteRequest, input map[string]any, template string, credential iyunbiaoCredential, headers map[string]string, baseURL string, cloudFile bool) (any, error) {
	if e.readTransit == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads are not configured.")
	}
	fileName, err := providers.ProviderInputString(input, "fileName")
	if err != nil {
		return nil, err
	}
	fileType, err := providers.ProviderInputString(input, "fileType")
	if err != nil {
		return nil, err
	}
	fileRecord, ok := input["file"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file must be an object with a fileId.")
	}
	fileID, err := providers.ProviderInputString(fileRecord, "fileId")
	if err != nil {
		return nil, err
	}
	id, err := strconv.ParseInt(fileID, 10, 64)
	if err != nil || id < 1 || req.Token == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileId must be a positive integer.")
	}
	_, content, err := e.readTransit(ctx, req.Token, id)
	if err != nil {
		return nil, err
	}
	if len(content) > iyunbiaoMaxUploadBytes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Attachment source exceeds the 64 MiB connector upload limit.")
	}
	parts := []providers.MultipartPart{
		{Name: "file", FileName: fileName, Content: content},
		{Name: "fileType", Content: []byte(fileType)},
	}
	path := "file"
	if cloudFile {
		path = "fileBox"
		if folder, ok := input["fileFolderPath"]; ok && folder != nil {
			parts = append(parts, providers.MultipartPart{Name: "fileFolderPath", Content: []byte(providers.ProviderStringValue(folder))})
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:    http.MethodPost,
		URL:       baseURL + "/" + template + "/" + path,
		Headers:   headers,
		Multipart: &providers.MultipartBody{Parts: parts},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AppKey, credential.Password)
	}
	payload, err := iyunbiaoJSON(raw, status)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AppKey, credential.Password)
	}
	result, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Yunbiao attachment response is invalid.")
	}
	if cloudFile {
		fileID := providers.ProviderStringOrEmpty(result["fileId"])
		if fileID == "" {
			fileID = providers.ProviderStringValue(result["objectId"])
		}
		if fileID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Yunbiao cloud file response is missing fileId or objectId.")
		}
		return map[string]any{"fileId": fileID, "file": result}, nil
	}
	objectID, ok := providers.ProviderInteger(result["objectId"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Yunbiao attachment response is missing objectId.")
	}
	return map[string]any{
		"fileId": objectID,
		"attachment": map[string]any{
			"文件ID": strconv.Itoa(objectID), "文件名": fileName, "上传人": credential.Account,
			"类型": fileType, "大小": len(content),
		},
	}, nil
}

func (e *iyunbiaoExecutor) downloadFile(ctx context.Context, req contract.ExecuteRequest, input map[string]any, template string, credential iyunbiaoCredential, headers map[string]string, baseURL string, cloudFile bool) (any, error) {
	if e.upload == nil || req.Token == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	fileName, err := providers.ProviderInputString(input, "fileName")
	if err != nil {
		return nil, err
	}
	path := "file/" + providers.ProviderStringValue(input["fileId"])
	if cloudFile {
		fileID, err := providers.ProviderInputString(input, "fileId")
		if err != nil {
			return nil, err
		}
		path = "fileBox/" + providers.JSEncode(fileID)
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              baseURL + "/" + template + "/" + path,
		Headers:          headers,
		ResponseHeader:   &responseHeader,
		MaxResponseBytes: 200 << 20,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AppKey, credential.Password)
	}
	if status < 200 || status >= 300 {
		_, jsonErr := iyunbiaoJSON(raw, status)
		return nil, providers.ProviderRedactAll(jsonErr, credential.AppKey, credential.Password)
	}
	mimeType := responseHeader.Get("Content-Type")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	record, err := e.upload(ctx, req.Token, fileName, raw, mimeType)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"file": map[string]any{
			"fileId":      strconv.FormatInt(record.ID, 10),
			"name":        record.Filename,
			"mimetype":    mimeType,
			"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
		},
		"fileName": fileName, "mimeType": mimeType,
	}, nil
}

func iyunbiaoHeaders(credential iyunbiaoCredential, token string) map[string]string {
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	digest := iyunbiaoMD5(now + credential.AppKey)
	headers := map[string]string{
		"x-eversheet-application-name": credential.AppName,
		"x-eversheet-request-sign":     digest + "," + now,
	}
	if token != "" {
		headers["x-eversheet-session-token"] = token
	}

	return headers
}

func iyunbiaoMD5(value string) string {
	sum := md5.Sum([]byte(value))

	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func iyunbiaoJSON(raw []byte, status int) (any, error) {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Yunbiao returned invalid JSON (HTTP %d).", status)
	}
	if record, ok := payload.(map[string]any); ok {
		if exception, ok := record["Exception"].(map[string]any); ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Yunbiao request failed (HTTP %d, code %v).", status, exception["code"])
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderExtractErrorMessage(raw))
	}

	return payload, nil
}
