package productivity

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const docparserBaseURL = "https://api.docparser.com"

type docparserExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDocparserExecutor() *docparserExecutor {
	return &docparserExecutor{}
}

func (e *docparserExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Docparser", providers.APIKeyHeader("api_key", ""))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, nil)
	input := req.Input
	query := url.Values{}
	method := http.MethodGet
	path := ""
	var form url.Values

	switch req.ActionID {
	case "docparser.ping":
		path = "/v1/ping"
	case "docparser.list_parsers":
		path = "/v1/parsers"
	case "docparser.get_parser_models":
		id, err := providers.ProviderInputString(input, "parserId")
		if err != nil {
			return nil, err
		}
		path = "/v1/parser/models/" + providers.JSEncode(id)
	case "docparser.upload_document_by_content":
		id, err := providers.ProviderInputString(input, "parserId")
		if err != nil {
			return nil, err
		}
		content, err := providers.ProviderInputString(input, "contentBase64")
		if err != nil {
			return nil, err
		}
		normalized := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
				return -1
			}
			return r
		}, content)
		decoded, err := base64.StdEncoding.DecodeString(normalized)
		if err != nil || len(decoded) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be valid base64.")
		}
		form = url.Values{"file_content": {normalized}}
		if name := providers.ProviderOptionalString(input, "fileName"); name != "" {
			form.Set("file_name", name)
		}
		if remoteID := providers.ProviderOptionalString(input, "remoteId"); remoteID != "" {
			form.Set("remote_id", remoteID)
		}
		method, path = http.MethodPost, "/v1/document/upload/"+providers.JSEncode(id)
		headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
	case "docparser.fetch_document_from_url":
		id, err := providers.ProviderInputString(input, "parserId")
		if err != nil {
			return nil, err
		}
		target, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		parsed, err := url.Parse(target)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
			providers.CheckPublicProviderTarget(parsed.Hostname()) != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "url must be a public HTTPS URL without credentials.")
		}
		form = url.Values{"url": {parsed.String()}}
		if remoteID := providers.ProviderOptionalString(input, "remoteId"); remoteID != "" {
			form.Set("remote_id", remoteID)
		}
		method, path = http.MethodPost, "/v2/document/fetch/"+providers.JSEncode(id)
	case "docparser.get_document_status":
		id, documentID, err := docparserParserDocument(input)
		if err != nil {
			return nil, err
		}
		path = "/v2/document/status/" + providers.JSEncode(id) + "/" + providers.JSEncode(documentID)
	case "docparser.get_document_result":
		id, documentID, err := docparserParserDocument(input)
		if err != nil {
			return nil, err
		}
		path = "/v1/results/" + providers.JSEncode(id) + "/" + providers.JSEncode(documentID)
		if format, ok, err := docparserOptionalEnum(input, "format", "object", "flat"); err != nil {
			return nil, err
		} else if ok {
			query.Set("format", format)
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "includeChildren"); err != nil {
			return nil, err
		} else if ok {
			query.Set("include_children", strconv.FormatBool(value))
		}
	case "docparser.get_multiple_document_results":
		id, err := providers.ProviderInputString(input, "parserId")
		if err != nil {
			return nil, err
		}
		path = "/v1/results/" + providers.JSEncode(id)
		if format, ok, err := docparserOptionalEnum(input, "format", "object", "flat"); err != nil {
			return nil, err
		} else if ok {
			query.Set("format", format)
		}
		if list, ok, err := docparserOptionalEnum(input, "list", "last_uploaded", "uploaded_after", "processed_after"); err != nil {
			return nil, err
		} else if ok {
			query.Set("list", list)
			if (list == "uploaded_after" || list == "processed_after") && providers.ProviderOptionalString(input, "date") == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "date is required for %s list mode.", list)
			}
		}
		docparserSetQuery(query, input, "limit", "date", "remote_id", "include_processing_queue")
		if value, ok, err := providers.ProviderOptionalBool(input, "includeProcessingQueue"); err != nil {
			return nil, err
		} else if ok {
			query.Set("include_processing_queue", strconv.FormatBool(value))
		}
		if sortBy, ok, err := docparserOptionalEnum(input, "sortBy", "parsed_at", "processed_at", "uploaded_at", "first_processed_at", "imported_at", "integrated_at", "dispatched_webhook_at", "preprocessed_at"); err != nil {
			return nil, err
		} else if ok {
			query.Set("sort_by", sortBy)
		}
		if sortOrder, ok, err := docparserOptionalEnum(input, "sortOrder", "ASC", "DESC"); err != nil {
			return nil, err
		} else if ok {
			query.Set("sort_order", sortOrder)
		}
	case "docparser.reparse_documents", "docparser.reintegrate_documents":
		id, err := providers.ProviderInputString(input, "parserId")
		if err != nil {
			return nil, err
		}
		ids, err := docparserDocumentIDs(input)
		if err != nil {
			return nil, err
		}
		method = http.MethodPost
		if req.ActionID == "docparser.reparse_documents" {
			path = "/v1/document/reparse/" + providers.JSEncode(id)
		} else {
			path = "/v1/document/reintegrate/" + providers.JSEncode(id)
		}
		form = url.Values{}
		for _, documentID := range ids {
			form.Add("document_ids[]", documentID)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = docparserBaseURL
	}
	call := providers.ProviderCall{
		Method: method, URL: providers.ProviderURL(base, path, query), Headers: headers,
	}
	if form != nil {
		call.Form = form
	}
	payload, err := providers.ProviderCallJSON(ctx, client, call, "Docparser", secret)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "docparser.ping":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Docparser ping response is invalid.")
		}
		return map[string]any{"msg": record["msg"]}, nil
	case "docparser.list_parsers", "docparser.get_parser_models":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Docparser parser list is invalid.")
		}
		parsers := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			label := providers.ProviderOptionalString(record, "label")
			if label == "" {
				label = providers.ProviderOptionalString(record, "name")
			}
			if _, ok := record["id"].(string); ok && label != "" {
				parsers = append(parsers, map[string]any{"id": record["id"], "label": label})
			}
		}
		if req.ActionID == "docparser.list_parsers" {
			return map[string]any{"parsers": parsers}, nil
		}
		return map[string]any{"models": parsers}, nil
	case "docparser.upload_document_by_content":
		record, _ := payload.(map[string]any)
		return map[string]any{
			"documentId": record["id"], "fileSize": record["file_size"],
			"quotaUsed": record["quota_used"], "quotaLeft": record["quota_left"],
			"quotaRefill": providers.ProviderNullableString(record["quota_refill"]),
		}, nil
	case "docparser.fetch_document_from_url":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Docparser fetch response is invalid.")
		}
		documentID := providers.ProviderOptionalString(record, "document_id")
		if documentID == "" {
			documentID = providers.ProviderOptionalString(record, "id")
		}
		message := providers.ProviderOptionalString(record, "message")
		if message == "" {
			message = providers.ProviderOptionalString(record, "msg")
		}
		upstreamParserID := providers.ProviderOptionalString(record, "parser_id")
		if upstreamParserID == "" {
			upstreamParserID = providers.ProviderOptionalString(input, "parserId")
		}
		return map[string]any{
			"documentId": documentID, "parserId": upstreamParserID,
			"remoteId": providers.ProviderNullableString(record["remote_id"]), "message": message,
		}, nil
	case "docparser.get_document_status":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Docparser document status is invalid.")
		}
		return map[string]any{"status": docparserStatus(record)}, nil
	case "docparser.get_document_result", "docparser.get_multiple_document_results":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Docparser results response is invalid.")
		}
		return map[string]any{"results": items}, nil
	case "docparser.reparse_documents":
		record, _ := payload.(map[string]any)
		return map[string]any{"totalReparsed": docparserInt(record, "total_reparsed"), "msg": providers.ProviderNullableString(record["msg"])}, nil
	default:
		record, _ := payload.(map[string]any)
		return map[string]any{"totalReintegrate": docparserInt(record, "total_reintegrate"), "msg": providers.ProviderNullableString(record["msg"])}, nil
	}
}

func docparserParserDocument(input map[string]any) (string, string, error) {
	parserID, err := providers.ProviderInputString(input, "parserId")
	if err != nil {
		return "", "", err
	}
	documentID, err := providers.ProviderInputString(input, "documentId")
	if err != nil {
		return "", "", err
	}

	return parserID, documentID, nil
}

func docparserDocumentIDs(input map[string]any) ([]string, error) {
	switch value := input["documentIds"].(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			return []string{strings.TrimSpace(value)}, nil
		}
	case []any:
		ids := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				ids = append(ids, strings.TrimSpace(text))
			}
		}
		if len(ids) > 0 {
			return ids, nil
		}
	}

	return nil, contract.Errorf(contract.ErrInvalidInput, "documentIds must contain at least one value.")
}

func docparserOptionalEnum(input map[string]any, name string, allowed ...string) (string, bool, error) {
	value := providers.ProviderOptionalString(input, name)
	if value == "" {
		return "", false, nil
	}
	for _, candidate := range allowed {
		if value == candidate {
			return value, true, nil
		}
	}

	return "", false, contract.Errorf(contract.ErrInvalidInput, "unsupported %s: %s", name, value)
}

func docparserSetQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		switch value := input[name].(type) {
		case string:
			if value != "" {
				query.Set(name, value)
			}
		case float64:
			query.Set(name, providers.ProviderStringValue(value))
		case int:
			query.Set(name, strconv.Itoa(value))
		}
	}
}

func docparserStatus(record map[string]any) map[string]any {
	return map[string]any{
		"token":                        record["token"],
		"remoteId":                     providers.ProviderNullableString(record["remote_id"]),
		"fileSource":                   providers.ProviderNullableString(record["file_source"]),
		"filename":                     providers.ProviderNullableString(record["filename"]),
		"mimeType":                     providers.ProviderNullableString(record["mime_type"]),
		"pages":                        docparserInt(record, "pages"),
		"supported":                    docparserBoolLike(record["supported"]),
		"importingInProgress":          docparserBoolLike(record["importing_in_progress"]),
		"processingInProgress":         docparserBoolLike(record["processing_in_progress"]),
		"webhookDispatchingInProgress": docparserBoolLike(record["webhook_dispatching_in_progress"]),
		"uploadedAt":                   docparserInt(record, "uploaded_at"),
		"importedAt":                   docparserInt(record, "imported_at"),
		"ocrStartedAt":                 docparserInt(record, "ocr_started_at"),
		"preprocessedAt":               docparserInt(record, "preprocessed_at"),
		"preprocessingInProgressAt":    docparserInt(record, "preprocessing_in_progress_at"),
		"processedAt":                  docparserInt(record, "processed_at"),
		"firstProcessedAt":             docparserInt(record, "first_processed_at"),
		"dispatchedWebhook":            docparserBoolLike(record["dispatched_webhook"]),
		"dispatchedWebhookAt":          docparserInt(record, "dispatched_webhook_at"),
		"dispatchedWebhookProblem":     docparserBoolLike(record["dispatched_webhook_problem"]),
		"webhooksCreated":              docparserInt(record, "webhooks_created"),
		"webhooksSent":                 docparserInt(record, "webhooks_sent"),
		"failedJobs":                   docparserStringArray(record["failed_jobs"]),
		"raw":                          record,
	}
}

func docparserInt(record map[string]any, key string) any {
	if value, ok, err := providers.ProviderOptionalInt(record, key); err == nil && ok {
		return value
	}

	return 0
}

func docparserBoolLike(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case float64:
		return typed != 0
	case string:
		normalized := strings.ToLower(strings.TrimSpace(typed))
		return normalized == "true" || normalized == "1"
	default:
		return false
	}
}

func docparserStringArray(value any) []any {
	items, _ := value.([]any)
	result := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}

	return result
}

func NewDocparserProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Docparser", docparserBaseURL, func(apiKey string) (string, string) {
		return "api_key", apiKey
	})
}
