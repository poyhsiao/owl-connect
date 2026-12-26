package productivity

import (
	"context"
	"net/http"
	"strconv"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const pdfAPIIOBaseURL = "https://pdf-api.io"

type pdfAPIIOExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewPDFAPIIOExecutor(upload providers.TransitUploader) *pdfAPIIOExecutor {
	return &pdfAPIIOExecutor{client: http.DefaultClient, baseURL: pdfAPIIOBaseURL, upload: upload}
}

func (e *pdfAPIIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PDF-API.io", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var body any
	switch req.ActionID {
	case "pdf_api_io.list_templates":
		path = "/api/templates"
	case "pdf_api_io.get_template":
		id, err := providers.ProviderInputString(input, "templateId")
		if err != nil {
			return nil, err
		}
		path = "/api/templates/" + providers.JSEncode(id)
	case "pdf_api_io.render_pdf":
		id, err := providers.ProviderInputString(input, "templateId")
		if err != nil {
			return nil, err
		}
		data, ok := input["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
		}
		method, path = http.MethodPost, "/api/templates/"+providers.JSEncode(id)+"/pdf"
		body = map[string]any{"data": data, "output": "url"}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(pdfAPIIOErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	switch req.ActionID {
	case "pdf_api_io.list_templates":
		list, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PDF-API.io template list response is invalid.")
		}
		templates := make([]any, 0, len(list))
		for _, item := range list {
			template, err := pdfAPIIONormalizeTemplate(item, false)
			if err != nil {
				return nil, err
			}
			templates = append(templates, template)
		}
		return map[string]any{"templates": templates}, nil
	case "pdf_api_io.get_template":
		template, err := pdfAPIIONormalizeTemplate(payload, true)
		if err != nil {
			return nil, err
		}
		return map[string]any{"template": template}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PDF-API.io returned a non-object payload.")
		}
		fileURL, _ := record["url"].(string)
		if fileURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PDF-API.io response missing url.")
		}
		templateID, _ := input["templateId"].(string)
		transit := pdfTransitDownload(ctx, e.client, e.upload, req.Token, fileURL, templateID+".pdf", "PDF-API.io")
		return map[string]any{"fileUrl": fileURL, "transitFile": transit}, nil
	}
}

func pdfAPIIONormalizeTemplate(value any, detail bool) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PDF-API.io returned a non-object payload.")
	}
	result := map[string]any{}
	for _, key := range []string{"id", "name", "type", "created_at"} {
		text, _ := record[key].(string)
		if text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PDF-API.io response missing %s.", key)
		}
		outputKey := key
		if key == "created_at" {
			outputKey = "createdAt"
		}
		result[outputKey] = text
	}
	result["meta"] = providers.ProviderNullableObject(record["meta"])
	variables := make([]any, 0)
	if list, ok := record["variables"].([]any); ok {
		for _, item := range list {
			variable, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "PDF-API.io returned an invalid variable.")
			}
			name, _ := variable["name"].(string)
			kind, _ := variable["type"].(string)
			if name == "" || kind == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "PDF-API.io variable missing name or type.")
			}
			variables = append(variables, map[string]any{"name": name, "type": kind})
		}
	}
	result["variables"] = variables
	if detail {
		for _, key := range []string{"team_name", "team_id"} {
			text, _ := record[key].(string)
			if text == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "PDF-API.io response missing %s.", key)
			}
			outputKey := "teamName"
			if key == "team_id" {
				outputKey = "teamId"
			}
			result[outputKey] = text
		}
	}

	return result, nil
}

func pdfAPIIOErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	if record, ok := payload.(map[string]any); ok {
		if list, ok := record["errors"].([]any); ok {
			for _, item := range list {
				if message := providers.ProviderErrorMessage(item); message != "" {
					return message
				}
			}
		}
	}
	return "PDF-API.io request failed with HTTP " + strconv.Itoa(status) + "."
}

// pdfTransitDownload stores a provider-hosted output file in transit storage
// when the uploader is configured, mirroring uploadProviderUrlToTransitFile.
func pdfTransitDownload(ctx context.Context, client *http.Client, upload providers.TransitUploader, token *models.RuntimeToken, fileURL, name, source string) any {
	if upload == nil {
		return nil
	}
	header := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:           http.MethodGet,
		URL:              fileURL,
		Headers:          map[string]string{"Accept": "*/*"},
		ResponseHeader:   &header,
		MaxResponseBytes: contract.MaxFileBytes,
	})
	if err != nil {
		return nil
	}
	if status < 200 || status >= 300 {
		return nil
	}
	mimeType := header.Get("content-type")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	record, err := upload(ctx, token, name, raw, mimeType)
	if err != nil {
		return nil
	}
	return map[string]any{
		"fileId":      record.ID,
		"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
		"sizeBytes":   len(raw),
		"name":        record.Filename,
		"mimeType":    mimeType,
	}
}
