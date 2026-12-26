package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const docsumoBaseURL = "https://app.docsumo.com"

var docsumoDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// DocsumoExecutor implements Docsumo document extraction and account actions.
type DocsumoExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDocsumoExecutor() *DocsumoExecutor { return &DocsumoExecutor{} }

func (e *DocsumoExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return docsumoBaseURL
}

func (e *DocsumoExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DocsumoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "docsumo.get_account_info", "docsumo.upload_document_from_url", "docsumo.list_documents",
		"docsumo.get_document_detail", "docsumo.get_extracted_data", "docsumo.get_documents_summary":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Docsumo", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "docsumo.get_account_info":
		data, err := e.data(ctx, auth, secret, "/api/v1/eevee/apikey/limit/", http.MethodGet, nil, nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"email": docsumoString(data, "email"), "fullName": docsumoString(data, "full_name"),
			"userId":            docsumoString(data, "user_id"),
			"monthlyDocCurrent": docsumoNumber(data, "monthly_doc_current"),
			"monthlyDocLimit":   docsumoNumber(data, "monthly_doc_limit"),
			"documentTypes":     docsumoDocumentTypes(data["document_types"]),
		}, nil
	case "docsumo.upload_document_from_url":
		docType, err := providers.ProviderInputString(req.Input, "docType")
		if err != nil {
			return nil, err
		}
		fileURL, err := docsumoPublicFileURL(req.Input["fileUrl"])
		if err != nil {
			return nil, err
		}
		form := url.Values{"file": {fileURL}, "file_type": {"url"}, "type": {docType}}
		if userDocID := providers.ProviderOptionalString(req.Input, "userDocId"); userDocID != "" {
			form.Set("user_doc_id", userDocID)
		}
		if meta, ok := req.Input["docMetaData"].(map[string]any); ok {
			encoded, err := json.Marshal(meta)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "docMetaData is not JSON serializable.")
			}
			form.Set("doc_meta_data", string(encoded))
		} else if req.Input["docMetaData"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "docMetaData must be an object.")
		}
		if value, ok := req.Input["reviewToken"].(bool); ok {
			form.Set("review_token", strconv.FormatBool(value))
		} else if req.Input["reviewToken"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "reviewToken must be a boolean.")
		}
		if password := providers.ProviderOptionalString(req.Input, "password"); password != "" {
			form.Set("password", password)
		}
		data, err := e.data(ctx, auth, secret, "/api/v1/eevee/apikey/upload/custom/", http.MethodPost, nil, form, nil)
		if err != nil {
			return nil, err
		}
		doc, err := docsumoRequireString(data, "doc_id")
		if err != nil {
			return nil, err
		}
		status, err := docsumoRequireString(data, "status")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"document": map[string]any{
				"createdAt": docsumoString(data, "created_at"), "docId": doc,
				"docMetaData": docsumoString(data, "doc_meta_data"), "email": docsumoString(data, "email"),
				"reviewUrl": docsumoString(data, "review_url"), "status": status,
				"title": docsumoString(data, "title"), "type": docsumoString(data, "type"),
				"userDocId": docsumoString(data, "user_doc_id"), "userId": docsumoString(data, "user_id"),
			},
		}, nil
	case "docsumo.list_documents":
		query, err := docsumoListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		data, err := e.data(ctx, auth, secret, "/api/v1/eevee/apikey/documents/all/", http.MethodGet, nil, nil, query)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"documents": docsumoDocumentList(data["documents"]),
			"pagination": map[string]any{
				"limit": docsumoIntValue(data["limit"]), "offset": docsumoIntValue(data["offset"]),
				"total": docsumoIntValue(data["total"]),
			},
		}, nil
	case "docsumo.get_document_detail":
		docID, err := providers.ProviderInputString(req.Input, "docId")
		if err != nil {
			return nil, err
		}
		path := "/api/v1/eevee/apikey/documents/detail/" + url.PathEscape(strings.TrimSpace(docID)) + "/"
		data, err := e.data(ctx, auth, secret, path, http.MethodGet, nil, nil, nil)
		if err != nil {
			return nil, err
		}
		document, ok := data["document"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "malformed Docsumo document detail response")
		}
		resolvedID, err := docsumoRequireString(data, "doc_id")
		if err != nil {
			return nil, err
		}
		pages, _ := data["pages"].([]any)
		if pages == nil {
			pages = []any{}
		}
		return map[string]any{
			"document": map[string]any{
				"data": docsumoObjectOrEmpty(document["data"]), "docId": resolvedID,
				"pages": pages, "previewImage": docsumoObjectOrNil(data["preview_image"]),
				"type": docsumoString(data, "type"), "typeTitle": docsumoString(data, "type_title"),
				"uploadedBy": docsumoObjectOrNil(data["uploaded_by"]), "userId": docsumoString(data, "user_id"),
			},
		}, nil
	case "docsumo.get_extracted_data":
		docID, err := providers.ProviderInputString(req.Input, "docId")
		if err != nil {
			return nil, err
		}
		path := "/api/v1/eevee/apikey/data/simplified/" + url.PathEscape(strings.TrimSpace(docID)) + "/"
		data, err := e.data(ctx, auth, secret, path, http.MethodGet, nil, nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"extractedData": data}, nil
	default:
		data, err := e.data(ctx, auth, secret, "/api/v1/mew/apikey/documents/summary/", http.MethodGet, nil, nil, nil)
		if err != nil {
			return nil, err
		}
		disabled := make([]any, 0)
		if items, ok := data["disabled_doc_types"].([]any); ok {
			for _, item := range items {
				if text, ok := item.(string); ok {
					disabled = append(disabled, text)
				}
			}
		}
		return map[string]any{
			"disabledDocTypes": disabled,
			"documentType":     docsumoSummaryDocumentType(data["document"]),
		}, nil
	}
}

func (e *DocsumoExecutor) data(ctx context.Context, auth providers.APIKeyAuth, secret, path, method string, body any, form url.Values, query url.Values) (map[string]any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if form != nil {
		call.Form = form
	} else if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	message := docsumoErrorMessage(payload)
	if message == "" && status >= 400 {
		message = fmt.Sprintf("Docsumo request failed with HTTP %d", status)
	}
	if status < 200 || status >= 300 || message != "" {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed Docsumo response")
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "malformed Docsumo response data")
	}

	return data, nil
}

func docsumoErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok {
			return strings.TrimSpace(text)
		}

		return ""
	}
	if state, ok := record["status"].(string); ok && state != "" && !strings.EqualFold(state, "success") {
		for _, key := range []string{"error", "message", "error_code"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}

		return "Docsumo request failed: " + state
	}

	return ""
}

func docsumoPublicFileURL(value any) (string, error) {
	raw, ok := value.(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "fileUrl must be a non-empty URL.")
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "fileUrl must be a public HTTP or HTTPS URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "fileUrl must not include credentials.")
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || host == "::1" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") ||
		strings.HasPrefix(host, "127.") || strings.HasPrefix(host, "10.") ||
		strings.HasPrefix(host, "192.168.") || strings.HasPrefix(host, "169.254.") ||
		(host == "172.16.0.0" || (strings.HasPrefix(host, "172.") && docsumoPrivate172(host))) {
		return "", contract.Errorf(contract.ErrInvalidInput, "fileUrl must be a public URL.")
	}

	return parsed.String(), nil
}

func docsumoPrivate172(host string) bool {
	parts := strings.Split(host, ".")
	if len(parts) != 4 {
		return false
	}
	second, err := strconv.Atoi(parts[1])
	if err != nil {
		return false
	}

	return second >= 16 && second <= 31
}

func docsumoListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	view := providers.ProviderOptionalString(input, "view")
	if view != "" && view != "files" && view != "folder" && view != "all_files" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "view must be files, folder, or all_files.")
	}
	folderID := providers.ProviderOptionalString(input, "folderId")
	if view == "folder" && folderID == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "folderId is required when view is folder.")
	}
	for name, target := range map[string]string{
		"view": "view", "folderId": "folder_id", "docType": "doc_type",
		"status": "status", "query": "q", "sortBy": "sort_by",
	} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(target, value)
		}
	}
	if status := query.Get("status"); status != "" && status != "reviewing" && status != "processed" && status != "erred" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "status must be reviewing, processed, or erred.")
	}
	if sortBy := query.Get("sort_by"); sortBy != "" && sortBy != "created_date.asc" && sortBy != "created_date.desc" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "sort_by must be created_date.asc or created_date.desc.")
	}
	for _, name := range []string{"limit", "offset"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			if value < 0 || (name == "limit" && value > 20) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is out of range.", name)
			}
			query.Set(name, strconv.Itoa(value))
		}
	}
	for _, name := range []string{"createdDateGte", "createdDateLte"} {
		value := providers.ProviderOptionalString(input, name)
		if value == "" {
			continue
		}
		if !docsumoDatePattern.MatchString(value) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be YYYY-MM-DD.", name)
		}
		prefix := "gte:"
		if name == "createdDateLte" {
			prefix = "lte:"
		}
		query.Add("created_date", prefix+value)
	}

	return query, nil
}

func docsumoString(record map[string]any, key string) any {
	if text, ok := record[key].(string); ok {
		return text
	}

	return nil
}

func docsumoObjectOrNil(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func docsumoObjectOrEmpty(value any) map[string]any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func docsumoIntValue(value any) any {
	if number, ok, err := providers.ProviderOptionalInt(map[string]any{"v": value}, "v"); err == nil && ok {
		return number
	}

	return nil
}

func docsumoNumber(record map[string]any, key string) any {
	if number, ok, err := providers.ProviderOptionalInt(map[string]any{"v": record[key]}, "v"); err == nil && ok {
		return number
	}

	return nil
}

func docsumoRequireString(record map[string]any, key string) (string, error) {
	text, ok := record[key].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "malformed Docsumo response: missing %s", key)
	}

	return text, nil
}

func docsumoBoolOrNil(value any) any {
	if value == nil {
		return nil
	}
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func docsumoDocumentTypes(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		title, _ := record["title"].(string)
		fieldValue, _ := record["value"].(string)
		if title != "" && fieldValue != "" {
			out = append(out, map[string]any{"title": title, "value": fieldValue})
		}
	}

	return out
}

func docsumoDocumentList(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		docID, ok := record["doc_id"].(string)
		if !ok || docID == "" {
			continue
		}
		preview := docsumoPreviewImage(record["preview_image"])
		uploadedBy := docsumoUploadedBy(record["uploaded_by"])
		processingTime, totalTime := docsumoTime(record["time_dict"])
		out = append(out, map[string]any{
			"approvedWithWarnings": docsumoBoolOrNil(record["approved_with_warnings"]),
			"createdAtIso":         docsumoString(record, "created_at_iso"),
			"displayType":          docsumoString(record, "display_type"), "docId": docID,
			"docMetaData": docsumoString(record, "doc_meta_data"),
			"folderId":    docsumoString(record, "folder_id"), "folderName": docsumoString(record, "folder_name"),
			"hasFeedback":   docsumoBoolOrNil(record["has_feedback"]),
			"modifiedAtIso": docsumoString(record, "modified_at_iso"), "previewImage": preview,
			"reviewUrl": docsumoString(record, "review_url"), "s3Filename": docsumoString(record, "s3_filename"),
			"status": docsumoString(record, "status"), "templateDocId": docsumoString(record, "template_doc_id"),
			"time":  map[string]any{"processingTime": processingTime, "totalTime": totalTime},
			"title": docsumoString(record, "title"), "type": docsumoString(record, "type"),
			"typeTitle": docsumoString(record, "type_title"), "uploadedBy": uploadedBy,
			"userDocId": docsumoString(record, "user_doc_id"),
		})
	}

	return out
}

func docsumoPreviewImage(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	imageURL, _ := record["url"].(string)
	width, wOK, _ := providers.ProviderOptionalInt(map[string]any{"v": record["width"]}, "v")
	height, hOK, _ := providers.ProviderOptionalInt(map[string]any{"v": record["height"]}, "v")
	if imageURL == "" || !wOK || !hOK {
		return nil
	}

	return map[string]any{"url": imageURL, "width": width, "height": height}
}

func docsumoUploadedBy(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return map[string]any{
		"avatarUrl": docsumoString(record, "avatar_url"), "email": docsumoString(record, "email"),
		"fullName": docsumoString(record, "full_name"), "userId": docsumoString(record, "user_id"),
	}
}

func docsumoTime(value any) (any, any) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}

	return docsumoFloat(record, "processing_time"), docsumoFloat(record, "total_time")
}

func docsumoFloat(record map[string]any, key string) any {
	number, ok, err := providers.ProviderOptionalNumber(map[string]any{"v": record[key]}, "v")
	if err != nil || !ok {
		return nil
	}

	return number
}

func docsumoSummaryDocumentType(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	models := make([]any, 0)
	if items, ok := record["models"].([]any); ok {
		for _, item := range items {
			if text, ok := item.(string); ok {
				models = append(models, text)
			}
		}
	}

	return map[string]any{
		"canUpload": docsumoBoolOrNil(record["can_upload"]), "category": docsumoString(record, "category"),
		"defaultType": docsumoBoolOrNil(record["default_type"]),
		"counts":      docsumoSummaryCounts(record["doc_counts"]),
		"docType":     docsumoString(record, "doc_type"), "excelType": docsumoBoolOrNil(record["excel_type"]),
		"flags": docsumoObjectOrNil(record["flags"]), "id": docsumoNumber(record, "id"),
		"isEditable": docsumoBoolOrNil(record["is_editable"]), "models": models,
		"title": docsumoString(record, "title"), "uploadEmail": docsumoString(record, "upload_email"),
		"userId": docsumoString(record, "user_id"),
	}
}

func docsumoSummaryCounts(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return map[string]any{
		"all": docsumoNumber(record, "all"), "processed": docsumoNumber(record, "processed"),
		"reviewing": docsumoNumber(record, "reviewing"),
	}
}
