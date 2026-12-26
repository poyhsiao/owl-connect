package productivity

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const docsautomatorBaseURL = "https://api.docsautomator.co"

type docsautomatorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDocsautomatorExecutor() *docsautomatorExecutor {
	return &docsautomatorExecutor{}
}

func (e *docsautomatorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DocsAutomator", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, nil)
	input := req.Input
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any

	switch req.ActionID {
	case "docsautomator.create_document", "docsautomator.create_document_async":
		docID := providers.ProviderOptionalString(input, "automationId")
		if docID == "" {
			docID = providers.ProviderOptionalString(input, "docId")
		}
		if docID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "automationId or docId is required.")
		}
		method, path = http.MethodPost, "/createDocument"
		body = docsautomatorCompact(map[string]any{
			"docId": docID, "data": input["data"], "documentName": input["documentName"],
			"webhookParams": input["webhookParams"], "docTemplateLink": input["docTemplateLink"],
		})
		if req.ActionID == "docsautomator.create_document_async" {
			body.(map[string]any)["async"] = true
		}
		if pdfs, ok, err := providers.ProviderOptionalList(input, "existingPdfs"); err != nil {
			return nil, err
		} else if ok {
			values := make([]any, 0, len(pdfs))
			for _, item := range pdfs {
				values = append(values, providers.ProviderStringValue(item))
			}
			body.(map[string]any)["existingPdfs"] = values
		}
		client := e.client
		if client == nil {
			client = http.DefaultClient
		}
		base := e.baseURL
		if base == "" {
			base = docsautomatorBaseURL
		}
		payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
			Method: method, URL: base + path, Body: body, Headers: headers,
		}, "DocsAutomator", secret)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DocsAutomator document response is invalid.")
		}
		if req.ActionID == "docsautomator.create_document_async" {
			return map[string]any{"job": docsautomatorAsyncJob(record)}, nil
		}
		return map[string]any{"document": docsautomatorDocument(record)}, nil
	case "docsautomator.get_document_job":
		jobID, err := providers.ProviderInputString(input, "jobId")
		if err != nil {
			return nil, err
		}
		path = "/job/" + providers.JSEncode(jobID)
	case "docsautomator.get_queue_stats":
		path = "/queue/stats"
	case "docsautomator.list_automations":
		path = "/automations"
	case "docsautomator.get_automation":
		path = "/automation"
		query, err = docsautomatorAutomationQuery(input)
		if err != nil {
			return nil, err
		}
	case "docsautomator.list_template_placeholders":
		path = "/listPlaceholdersV2"
		query, err = docsautomatorAutomationQuery(input)
		if err != nil {
			return nil, err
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
		base = docsautomatorBaseURL
	}
	payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method: method, URL: providers.ProviderURL(base, path, query), Headers: headers,
	}, "DocsAutomator", secret)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DocsAutomator returned an invalid response.")
	}
	switch req.ActionID {
	case "docsautomator.get_document_job":
		job := docsautomatorJob(record)
		var document any
		if result, ok := record["result"].(map[string]any); ok {
			document = docsautomatorDocument(result)
		}
		return map[string]any{"job": job, "document": document}, nil
	case "docsautomator.get_queue_stats":
		return map[string]any{"queue": docsautomatorQueueStats(record)}, nil
	case "docsautomator.list_automations":
		items, _ := record["automations"].([]any)
		automations := make([]any, 0, len(items))
		for _, item := range items {
			if object, ok := item.(map[string]any); ok {
				automations = append(automations, docsautomatorAutomation(object))
			}
		}
		return map[string]any{"automations": automations}, nil
	case "docsautomator.get_automation":
		automation, _ := record["automation"].(map[string]any)
		return map[string]any{"automation": docsautomatorAutomation(automation)}, nil
	default:
		placeholders, _ := record["placeholders"].(map[string]any)
		out := map[string]any{}
		for key, value := range placeholders {
			items, _ := value.([]any)
			values := make([]string, 0, len(items))
			for _, item := range items {
				values = append(values, providers.ProviderStringValue(item))
			}
			out[key] = values
		}
		return map[string]any{"placeholders": out}, nil
	}
}

func docsautomatorAutomationQuery(input map[string]any) (url.Values, error) {
	automationID := providers.ProviderOptionalString(input, "automationId")
	docID := providers.ProviderOptionalString(input, "docId")
	if automationID == "" && docID == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "automationId or docId is required.")
	}
	query := url.Values{}
	if automationID != "" {
		query.Set("automationId", automationID)
	} else {
		query.Set("docId", docID)
	}

	return query, nil
}

func docsautomatorCompact(input map[string]any) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil || value == "" {
			continue
		}
		result[key] = value
	}

	return result
}

func docsautomatorNullable(value any) any {
	if value == nil {
		return nil
	}

	return value
}

func docsautomatorNullableInt(value any) any {
	if id, ok, err := providers.ProviderOptionalInt(map[string]any{"v": value}, "v"); err == nil && ok {
		return id
	}

	return nil
}

func docsautomatorQueueStats(record map[string]any) map[string]any {
	out := map[string]any{"raw": record}
	for _, key := range []string{"waiting", "active", "completed", "failed", "delayed"} {
		number, ok, err := providers.ProviderOptionalInt(record, key)
		if err == nil && ok {
			out[key] = number
		} else {
			out[key] = 0
		}
	}

	return out
}

func docsautomatorAsyncJob(record map[string]any) map[string]any {
	jobID, _ := record["jobId"].(string)
	if jobID == "" {
		jobID, _ = record["id"].(string)
	}
	return map[string]any{
		"message": providers.ProviderNullableString(record["message"]),
		"jobId":   jobID,
		"logId":   providers.ProviderNullableString(record["logId"]),
		"raw":     record,
	}
}

func docsautomatorJob(record map[string]any) map[string]any {
	return map[string]any{
		"jobId":       providers.ProviderNullableString(record["jobId"]),
		"status":      providers.ProviderNullableString(record["status"]),
		"progress":    docsautomatorNullableInt(record["progress"]),
		"createdAt":   providers.ProviderNullableString(record["createdAt"]),
		"processedOn": providers.ProviderNullableString(record["processedOn"]),
		"finishedOn":  providers.ProviderNullableString(record["finishedOn"]),
		"attempts":    docsautomatorNullableInt(record["attempts"]),
		"error":       providers.ProviderNullableString(record["error"]),
		"raw":         record,
	}
}

func docsautomatorDocument(record map[string]any) map[string]any {
	links, _ := record["signingLinks"].([]any)
	signing := make([]any, 0, len(links))
	for _, item := range links {
		link, ok := item.(map[string]any)
		if !ok {
			continue
		}
		signing = append(signing, map[string]any{
			"signerIndex": docsautomatorNullableInt(link["signerIndex"]),
			"email":       providers.ProviderNullableString(link["email"]),
			"name":        providers.ProviderNullableString(link["name"]),
			"signingUrl":  providers.ProviderNullableString(link["signingUrl"]),
			"status":      providers.ProviderNullableString(link["status"]),
		})
	}
	return map[string]any{
		"message":              providers.ProviderNullableString(record["message"]),
		"pdfUrl":               providers.ProviderNullableString(record["pdfUrl"]),
		"documentName":         providers.ProviderNullableString(record["documentName"]),
		"googleDocUrl":         providers.ProviderNullableString(record["googleDocUrl"]),
		"googleDrivePdfUrl":    providers.ProviderNullableString(record["savePdfGoogleDriveUrl"]),
		"googleDrivePdfFileId": providers.ProviderNullableString(record["savePdfGoogleDriveFileId"]),
		"signingSessionId":     providers.ProviderNullableString(record["signingSessionId"]),
		"signingStatus":        providers.ProviderNullableString(record["signingStatus"]),
		"signingLinks":         signing,
		"raw":                  record,
	}
}

func docsautomatorAutomation(record map[string]any) map[string]any {
	if record == nil {
		record = map[string]any{}
	}
	return map[string]any{
		"id":                      providers.ProviderNullableString(record["_id"]),
		"title":                   providers.ProviderNullableString(record["title"]),
		"dataSourceName":          providers.ProviderNullableString(record["dataSourceName"]),
		"dataSource":              docsautomatorNullable(record["dataSource"]),
		"docTemplateLink":         providers.ProviderNullableString(record["docTemplateLink"]),
		"newDocumentNameField":    providers.ProviderNullableString(record["newDocumentNameField"]),
		"isActive":                providers.ProviderNullableBool(record["isActive"]),
		"saveGoogleDoc":           providers.ProviderNullableBool(record["saveGoogleDoc"]),
		"locale":                  providers.ProviderNullableString(record["locale"]),
		"formatNumbersWithLocale": providers.ProviderNullableBool(record["formatNumbersWithLocale"]),
		"pdfExpiration":           providers.ProviderNullableString(record["pdfExpiration"]),
		"dateCreated":             providers.ProviderNullableString(record["dateCreated"]),
		"lastPreviewPdf":          providers.ProviderNullableString(record["lastPreviewPdf"]),
		"raw":                     record,
	}
}

func NewDocsautomatorProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("DocsAutomator", docsautomatorBaseURL, func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	})
}
