package productivity

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	fuxinBaseURL       = "https://servicesapi.foxitsoftware.cn/api/"
	fuxinMaxSourceSize = 100 << 20
)

type fuxinCredential struct {
	ClientID string `json:"clientId"`
	Secret   string `json:"secret"`
}

type fuxinField struct {
	Form    string
	Input   string
	Default string
	JSON    bool // marshal object or array input as JSON string
	Int     bool
	Number  bool
}

type fuxinSource struct {
	DocID    string
	File     string
	Binary   string
	Fallback string
}

type fuxinActionSpec struct {
	Path    string
	Fields  []fuxinField
	Sources []fuxinSource
}

var fuxinActions = map[string]fuxinActionSpec{
	"fuxin.upload_file": {Path: "/file/upload"},
	"fuxin.create_pdf_from_document": {
		Path:    "/document/create",
		Fields:  []fuxinField{{Form: "format", Input: "inputFormat"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-input"}},
	},
	"fuxin.create_pdf_from_html": {
		Path:    "/document/createFromHtml",
		Fields:  []fuxinField{{Form: "format", Input: "format", Default: "html"}, {Form: "url", Input: "url"}, {Form: "config", Input: "config", JSON: true}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-html"}},
	},
	"fuxin.convert_document": {
		Path:    "/document/convert",
		Fields:  []fuxinField{{Form: "format", Input: "outputFormat"}, {Form: "config", Input: "imageConfig", JSON: true}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.compare_documents": {
		Path:   "/document/compare",
		Fields: []fuxinField{{Form: "resultType", Default: "json"}, {Form: "compareType", Default: "all"}},
		Sources: []fuxinSource{
			{DocID: "baseDocId", File: "baseFile", Binary: "inputBaseDocument", Fallback: "foxit-compare-base"},
			{DocID: "compareDocId", File: "compareFile", Binary: "inputCompareDocument", Fallback: "foxit-compare-target"},
		},
	},
	"fuxin.protect_document": {
		Path: "/document/protect",
		Fields: []fuxinField{
			{Form: "passwordProtection", Input: "passwordProtection", JSON: true},
			{Form: "permission", Input: "permission", JSON: true},
			{Form: "encryptionAlgorithm", Input: "encryptionAlgorithm"},
		},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.manipulate_document_pages": {
		Path:    "/document/manipulation",
		Fields:  []fuxinField{{Form: "config", Input: "config", JSON: true}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.merge_documents": {
		Path:   "/document/combine",
		Fields: []fuxinField{{Form: "docIds", Input: "docIds", JSON: true}, {Form: "config", Input: "config", JSON: true}},
	},
	"fuxin.split_document": {
		Path:    "/document/split",
		Fields:  []fuxinField{{Form: "config", Input: "pageCount"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.compress_document": {
		Path:    "/document/compress",
		Fields:  []fuxinField{{Form: "compressionLevel", Input: "compressionLevel"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.remove_password_from_document": {
		Path:    "/document/removePassword",
		Fields:  []fuxinField{{Form: "password", Input: "password"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.linearize_document": {
		Path:    "/document/linearize",
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.flatten_document": {
		Path:    "/document/flatten",
		Fields:  []fuxinField{{Form: "pageRange", Input: "pageRange"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.extract_document": {
		Path:    "/document/extract",
		Fields:  []fuxinField{{Form: "mode", Input: "mode"}, {Form: "pageRange", Input: "pageRange"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.get_pages_basic_info": {
		Path:    "/document/pagesBasicInfo",
		Fields:  []fuxinField{{Form: "pageRange", Input: "pageRange"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.check_pages_are_scanned": {
		Path:    "/document/pagesIsScanned",
		Fields:  []fuxinField{{Form: "pageRange", Input: "pageRange"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
	"fuxin.ocr_document": {
		Path:    "/document/ocr",
		Fields:  []fuxinField{{Form: "lang", Default: "eng"}, {Form: "outputFormat", Default: "text"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-ocr"}},
	},
	"fuxin.convert_office_document_to_images": {
		Path:    "/document/office2image",
		Fields:  []fuxinField{{Form: "format", Input: "format"}, {Form: "dpi", Input: "dpi"}, {Form: "destImgSuffix", Input: "destImgSuffix"}},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-office"}},
	},
	"fuxin.watermark_document": {
		Path: "/document/watermark",
		Fields: []fuxinField{
			{Form: "pageRange", Input: "pageRange"}, {Form: "type", Default: "textObject"},
			{Form: "position", Input: "position", Int: true}, {Form: "offsetX", Input: "offsetX", Number: true},
			{Form: "offsetY", Input: "offsetY", Number: true}, {Form: "flagOnTopOfPage", Input: "flagOnTopOfPage", Int: true},
			{Form: "flagNoPrint", Input: "flagNoPrint", Int: true}, {Form: "flagInvisible", Input: "flagInvisible", Int: true},
			{Form: "scaleX", Default: "1", Number: true}, {Form: "scaleY", Default: "1", Number: true},
			{Form: "rotation", Input: "rotation", Number: true}, {Form: "opacity", Input: "opacity", Int: true},
			{Form: "font", Input: "font", JSON: true}, {Form: "imageDocId", Input: "imageDocId"},
		},
		Sources: []fuxinSource{{DocID: "docId", File: "file", Binary: "inputDocument", Fallback: "foxit-pdf"}},
	},
}

// fuxinExecutor implements Foxit Cloud API document actions.
type fuxinExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewFuxinExecutor(upload ...providers.TransitUploader) *fuxinExecutor {
	e := &fuxinExecutor{client: http.DefaultClient, baseURL: fuxinBaseURL}
	if len(upload) > 0 {
		e.upload = upload[0]
	}

	return e
}

func (e *fuxinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readFuxinCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	switch req.ActionID {
	case "fuxin.get_task":
		taskID, err := providers.ProviderInputString(input, "taskId")
		if err != nil {
			return nil, err
		}
		payload, _, err := e.request(ctx, credential, http.MethodGet, "/task", map[string]string{"taskId": taskID}, nil, nil)
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		if data, ok := record["data"].(map[string]any); ok {
			return fuxinTaskStatus(data, ""), nil
		}
		return fuxinTaskStatus(record, ""), nil
	case "fuxin.get_user_stock":
		payload, _, err := e.request(ctx, credential, http.MethodGet, "/user/stock", nil, nil, nil)
		return payload, err
	case "fuxin.download_file":
		return e.downloadFile(ctx, credential, input)
	}

	if req.ActionID == "fuxin.upload_file" {
		return e.uploadFile(ctx, credential, input)
	}
	spec, ok := fuxinActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	fields, signParams, err := fuxinBuildFields(spec, input)
	if err != nil {
		return nil, err
	}
	parts := make([]providers.MultipartPart, 0, len(fields)+len(spec.Sources))
	for name, value := range fields {
		parts = append(parts, providers.MultipartPart{Name: name, Content: []byte(value)})
	}
	for _, source := range spec.Sources {
		if docID := providers.ProviderOptionalString(input, source.DocID); docID != "" {
			signParams[source.DocID] = docID
			parts = append(parts, providers.MultipartPart{Name: source.DocID, Content: []byte(docID)})
			continue
		}
		fileInput, ok := input[source.File].(map[string]any)
		if !ok || fileInput == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s or %s is required.", source.DocID, source.File)
		}
		if fileURL := providers.ProviderOptionalString(fileInput, "url"); fileURL != "" {
			signParams[source.File] = fileURL
			parts = append(parts, providers.MultipartPart{Name: source.File, Content: []byte(fileURL)})
			continue
		}
		part, _, _, err := fuxinFilePart(fileInput, source.File, source.Binary, source.Fallback+".pdf")
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
	}
	for key, value := range signParams {
		if _, present := fields[key]; !present {
			parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(value)})
		}
	}
	if req.ActionID == "fuxin.merge_documents" {
		if len(signParams["docIds"]) == 0 {
			part, key, signValue, err := fuxinFilePart(input["zipFile"], "zipFile", "inputZipDocument", "foxit-merge.zip")
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)
			signParams[key] = signValue
		}
	}
	if req.ActionID == "fuxin.watermark_document" && signParams["imageDocId"] == "" && fields["type"] == "imageObject" {
		part, _, _, err := fuxinFilePart(input["imageFile"], "imageFile", "watermarkImage", "foxit-watermark.png")
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
	}

	payload, _, err := e.request(ctx, credential, http.MethodPost, spec.Path, signParams, nil, &providers.MultipartBody{Parts: parts})
	if err != nil {
		return nil, err
	}
	data, _ := payload.(map[string]any)["data"].(map[string]any)
	switch req.ActionID {
	case "fuxin.upload_file":
		return fuxinUploadResult(data)
	default:
		taskInfo, _ := data["taskInfo"].(map[string]any)
		taskID := fuxinStringOr(taskInfo["taskId"], taskInfo["taskid"])
		if taskID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Foxit returned a malformed task submission response.")
		}
		detail, _ := data["detail"].(map[string]any)
		return map[string]any{"taskId": taskID, "checkParams": detail["checkParams"]}, nil
	}
}

func fuxinBuildFields(spec fuxinActionSpec, input map[string]any) (map[string]string, map[string]string, error) {
	fields := make(map[string]string)
	sign := make(map[string]string)
	for _, field := range spec.Fields {
		value := input[field.Input]
		if field.Default != "" && value == nil {
			value = field.Default
		}
		if value == nil {
			continue
		}
		var text string
		switch {
		case field.JSON:
			raw, err := json.Marshal(value)
			if err != nil {
				return nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s is not JSON serializable.", field.Input)
			}
			text = string(raw)
		case field.Int:
			number, ok, err := providers.ProviderOptionalInt(input, field.Input)
			if err != nil || !ok {
				return nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", field.Input)
			}
			text = strconv.Itoa(number)
		case field.Number:
			number, ok, err := providers.ProviderOptionalNumber(input, field.Input)
			if err != nil || !ok {
				return nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a number.", field.Input)
			}
			text = providers.ProviderStringValue(number)
		default:
			text = providers.ProviderStringValue(value)
		}
		if text == "" {
			continue
		}
		fields[field.Form] = text
		sign[field.Form] = text
	}
	if spec.Path == "/document/split" {
		count, err := providers.ProviderRequiredInt(input, "pageCount")
		if err != nil {
			return nil, nil, err
		}
		config := fmt.Sprintf(`{"pageCount":%d}`, count)
		fields["config"], sign["config"] = config, config
	}
	if spec.Path == "/document/compare" {
		if _, ok := fields["resultType"]; !ok {
			fields["resultType"], sign["resultType"] = "json", "json"
		}
		if _, ok := fields["compareType"]; !ok {
			fields["compareType"], sign["compareType"] = "all", "all"
		}
	}
	if spec.Path == "/document/watermark" {
		kind := fields["type"]
		if kind == "imageObject" {
			if imageDocID := providers.ProviderOptionalString(input, "imageDocId"); imageDocID != "" {
				sign["imageDocId"] = imageDocID
			}
		} else if fields["font"] == "" {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "font is required when type is textObject")
		}
	}
	if spec.Path == "/document/protect" && fields["passwordProtection"] == "" {
		return nil, nil, contract.Errorf(contract.ErrInvalidInput, "passwordProtection is required")
	}
	if spec.Path == "/document/manipulation" && fields["config"] == "" {
		return nil, nil, contract.Errorf(contract.ErrInvalidInput, "config is required")
	}

	return fields, sign, nil
}

func (e *fuxinExecutor) request(ctx context.Context, credential fuxinCredential, method, apiPath string, signParams, queryParams map[string]string, multipart *providers.MultipartBody) (any, http.Header, error) {
	sign := make(map[string]string, len(signParams)+1)
	for key, value := range signParams {
		sign[key] = value
	}
	sign["clientId"] = credential.ClientID
	values := url.Values{}
	for key, value := range sign {
		values.Set(key, value)
	}
	sum := md5.Sum([]byte(values.Encode() + "&sk=" + credential.Secret))
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(apiPath, "/")
	query := url.Values{}
	query.Set("clientId", credential.ClientID)
	query.Set("sn", hex.EncodeToString(sum[:]))
	for key, value := range queryParams {
		query.Set(key, value)
	}
	target += "?" + query.Encode()

	call := providers.ProviderCall{Method: method, URL: target}
	if multipart != nil {
		call.Multipart = multipart
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, nil, providers.ProviderRedactError(err, credential.Secret)
	}
	if status < 200 || status >= 300 {
		return nil, nil, providers.ProviderRedactError(fuxinStatusError(raw, status), credential.Secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, nil, providers.ProviderRedactError(err, credential.Secret)
	}
	record, _ := payload.(map[string]any)
	if code, ok := providers.ProviderInteger(record["code"]); ok && code != 0 {
		return nil, nil, providers.ProviderRedactError(fuxinStatusError(raw, status), credential.Secret)
	}

	return payload, nil, nil
}

func (e *fuxinExecutor) uploadFile(ctx context.Context, credential fuxinCredential, input map[string]any) (any, error) {
	fileInput, ok := input["file"].(map[string]any)
	if !ok || fileInput == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file is required")
	}
	sign := map[string]string{}
	parts := []providers.MultipartPart{}
	if fileURL := providers.ProviderOptionalString(fileInput, "url"); fileURL != "" {
		sign["fileUrl"] = fileURL
		parts = append(parts, providers.MultipartPart{Name: "fileUrl", Content: []byte(fileURL)})
	} else {
		part, key, signValue, err := fuxinFilePart(fileInput, "file", "file", "foxit-upload.pdf")
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
		sign[key] = signValue
	}
	payload, _, err := e.request(ctx, credential, http.MethodPost, "/file/upload", sign, nil, &providers.MultipartBody{Parts: parts})
	if err != nil {
		return nil, err
	}
	data, _ := payload.(map[string]any)["data"].(map[string]any)

	return fuxinUploadResult(data)
}

func fuxinFilePart(value any, fieldName, binaryField, fallbackName string) (providers.MultipartPart, string, string, error) {
	fileInput, ok := value.(map[string]any)
	if !ok || fileInput == nil {
		return providers.MultipartPart{}, "", "", contract.Errorf(contract.ErrInvalidInput, "%s is required", fieldName)
	}
	if fileURL := providers.ProviderOptionalString(fileInput, "url"); fileURL != "" {
		return providers.MultipartPart{Name: fieldName, Content: []byte(fileURL)}, fieldName, fileURL, nil
	}
	encoded := providers.ProviderOptionalString(fileInput, "contentBase64")
	if encoded == "" {
		return providers.MultipartPart{}, "", "", contract.Errorf(contract.ErrInvalidInput, "%s.url or %s.contentBase64 is required", fieldName, fieldName)
	}
	content, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(content) == 0 || len(content) > fuxinMaxSourceSize {
		return providers.MultipartPart{}, "", "", contract.Errorf(contract.ErrInvalidInput, "%s.contentBase64 must be valid base64 within 100 MB", fieldName)
	}
	name := providers.ProviderOptionalString(fileInput, "name")
	if name == "" {
		name = fallbackName
	}

	return providers.MultipartPart{Name: binaryField, FileName: name, Content: content}, "", "", nil
}

func (e *fuxinExecutor) downloadFile(ctx context.Context, credential fuxinCredential, input map[string]any) (any, error) {
	docID, err := providers.ProviderInputString(input, "docId")
	if err != nil {
		return nil, err
	}
	fileName := providers.ProviderOptionalString(input, "fileName")
	sign := url.Values{"clientId": {credential.ClientID}, "docId": {docID}}
	if fileName != "" {
		sign.Set("fileName", fileName)
	}
	sum := md5.Sum([]byte(sign.Encode() + "&sk=" + credential.Secret))
	query := url.Values{
		"clientId": {credential.ClientID},
		"sn":       {hex.EncodeToString(sum[:])},
		"docId":    {docID},
	}
	if fileName != "" {
		query.Set("fileName", fileName)
	}
	target := strings.TrimRight(e.baseURL, "/") + "/download?" + query.Encode()
	raw, status, header, err := e.downloadCall(ctx, target)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.Secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(fuxinStatusError(raw, status), credential.Secret)
	}
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Transit file storage is not enabled.")
	}
	if fileName == "" {
		_, params, _ := mime.ParseMediaType(header.Get("Content-Disposition"))
		fileName = params["filename"]
	}
	if fileName == "" {
		fileName = "foxit-download.pdf"
	}
	mimeType := header.Get("Content-Type")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	file, err := e.upload(ctx, nil, fileName, raw, mimeType)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.Secret)
	}

	return map[string]any{
		"file":          map[string]any{"name": fileName, "mimetype": mimeType, "downloadUrl": "/v1/files/" + strconv.FormatInt(file.ID, 10)},
		"contentLength": len(raw),
	}, nil
}

func (e *fuxinExecutor) downloadCall(ctx context.Context, target string) ([]byte, int, http.Header, error) {
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            target,
		Headers:        map[string]string{"accept": "*/*"},
		ResponseHeader: &header,
	})

	return raw, status, header, err
}

func fuxinUploadResult(data map[string]any) (any, error) {
	fileName := fuxinStringOr(data["filename"], data["fileName"])
	docID := fuxinStringOr(data["docid"], data["docId"])
	size, ok := providers.ProviderInteger(data["filesize"])
	if !ok {
		size, ok = providers.ProviderInteger(data["fileSize"])
	}
	if fileName == "" || docID == "" || !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Foxit returned a malformed upload response.")
	}

	return map[string]any{"fileName": fileName, "docId": docID, "fileSize": size}, nil
}

func fuxinTaskStatus(data map[string]any, runningDetail string) map[string]any {
	taskInfo, _ := data["taskInfo"].(map[string]any)
	percentage, hasPercentage := providers.ProviderInteger(taskInfo["percentage"])
	var percentValue any
	if hasPercentage {
		percentValue = percentage
	}
	detail := runningDetail
	if detail == "" {
		detail = providers.ProviderOptionalString(data, "detail")
	}
	isRunning := runningDetail != "" || (hasPercentage && percentage < 100)
	var scanned map[string]any
	if record, ok := taskInfo["pagesIsScannedResult"].(map[string]any); ok {
		scanned = map[string]any{}
		for key, value := range record {
			if _, ok := value.(bool); ok {
				scanned[key] = value
			}
		}
	}
	var pagesInfo []any
	if items, ok := taskInfo["pagesInfo"].([]any); ok {
		pagesInfo = make([]any, 0, len(items))
		for _, item := range items {
			record, _ := item.(map[string]any)
			index, _ := providers.ProviderInteger(record["pageIndex"])
			pagesInfo = append(pagesInfo, map[string]any{
				"pageIndex": index,
				"rotation":  providers.ProviderNullableNumber(record["rotation"]),
				"width":     providers.ProviderNullableNumber(record["width"]),
				"height":    providers.ProviderNullableNumber(record["height"]),
			})
		}
	}

	return map[string]any{
		"docId":                fuxinStringOr(taskInfo["docId"], taskInfo["docid"]),
		"percentage":           percentValue,
		"isRunning":            isRunning,
		"detail":               providers.ProviderNullableString(detail),
		"pagesIsScannedResult": scanned,
		"pagesInfo":            pagesInfo,
	}
}

func fuxinStatusError(raw []byte, status int) error {
	message := providers.ProviderJSONErrorMessage(raw, "msg", "message", "detail", "error")
	if message == "" {
		message = fmt.Sprintf("fuxin request failed with HTTP %d", status)
	}
	var record map[string]any
	_ = json.Unmarshal(raw, &record)
	code, _ := providers.ProviderInteger(record["code"])
	switch {
	case status == http.StatusTooManyRequests:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case code == 600020 || status == http.StatusUnauthorized || status == http.StatusForbidden:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case code == 600000 || code == 600001 || status == http.StatusBadRequest:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func fuxinStringOr(first, second any) string {
	if text := providers.ProviderStringOrEmpty(first); text != "" {
		return text
	}

	return providers.ProviderStringOrEmpty(second)
}

func readFuxinCredential(raw string) (fuxinCredential, error) {
	var credential fuxinCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The fuxin Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The fuxin Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.Secret = strings.TrimSpace(credential.Secret)
	if credential.ClientID == "" || credential.Secret == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The fuxin Connection credential needs clientId and secret.")
	}

	return credential, nil
}
