package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var docugenerateRegions = map[string]string{
	"us": "https://api.docugenerate.com/v1",
	"eu": "https://api.eu.docugenerate.com/v1",
	"uk": "https://api.uk.docugenerate.com/v1",
	"au": "https://api.au.docugenerate.com/v1",
}

var docugenerateOutputFormats = map[string]bool{
	".docx": true, ".doc": true, ".odt": true, ".txt": true, ".html": true, ".png": true,
	".pdf": true, ".pdf/a-1b": true, ".pdf/a-2b": true, ".pdf/a-3b": true,
}

// DocugenerateExecutor implements DocuGenerate template and document actions.
type DocugenerateExecutor struct {
	Client          *http.Client
	BaseURLByRegion map[string]string
}

func NewDocugenerateExecutor() *DocugenerateExecutor { return &DocugenerateExecutor{} }

func (e *DocugenerateExecutor) baseURL(region string) string {
	if e.BaseURLByRegion != nil {
		if base, ok := e.BaseURLByRegion[region]; ok {
			return base
		}
	}

	return docugenerateRegions[region]
}

func (e *DocugenerateExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DocugenerateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "docugenerate.list_templates", "docugenerate.get_template", "docugenerate.generate_document",
		"docugenerate.list_documents", "docugenerate.get_document", "docugenerate.update_document",
		"docugenerate.delete_document":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential struct {
		APIKey string `json:"apiKey"`
		Region string `json:"region"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DocuGenerate Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DocuGenerate Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DocuGenerate Connection credential needs an apiKey.")
	}
	region := strings.ToLower(strings.TrimSpace(credential.Region))
	if region == "" {
		region = "us"
	}
	if _, ok := docugenerateRegions[region]; !ok {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DocuGenerate Connection region must be us, eu, uk, or au.")
	}
	baseURL := e.baseURL(region)
	if baseURL == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The DocuGenerate Connection region must be us, eu, uk, or au.")
	}
	headers := map[string]string{"Authorization": apiKey}

	switch req.ActionID {
	case "docugenerate.list_templates":
		folders, err := docugenerateStringSlice(req.Input, "folder")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, folder := range folders {
			query.Add("folder", folder)
		}
		payload, err := e.request(ctx, headers, apiKey, baseURL+"/template"+docugenerateQuery(query), http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		items, err := docugenerateArray(payload, "template list")
		if err != nil {
			return nil, err
		}
		templates := make([]any, 0, len(items))
		for _, item := range items {
			record, err := docugenerateObject(item, "template")
			if err != nil {
				return nil, err
			}
			templates = append(templates, docugenerateNormalizeTemplate(record))
		}

		return map[string]any{"templates": templates}, nil
	case "docugenerate.get_template":
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, baseURL+"/template/"+url.PathEscape(templateID), http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		record, err := docugenerateObject(payload, "template")
		if err != nil {
			return nil, err
		}

		return map[string]any{"template": docugenerateNormalizeTemplate(record)}, nil
	case "docugenerate.generate_document":
		body, err := docugenerateGenerateBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, baseURL+"/document", http.MethodPost, body)
		if err != nil {
			return nil, err
		}
		record, err := docugenerateObject(payload, "document")
		if err != nil {
			return nil, err
		}

		return map[string]any{"document": docugenerateNormalizeDocument(record)}, nil
	case "docugenerate.list_documents":
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		endpoint := baseURL + "/document?" + url.Values{"template_id": {templateID}}.Encode()
		payload, err := e.request(ctx, headers, apiKey, endpoint, http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		items, err := docugenerateArray(payload, "document list")
		if err != nil {
			return nil, err
		}
		documents := make([]any, 0, len(items))
		for _, item := range items {
			record, err := docugenerateObject(item, "document")
			if err != nil {
				return nil, err
			}
			documents = append(documents, docugenerateNormalizeDocument(record))
		}

		return map[string]any{"documents": documents}, nil
	case "docugenerate.get_document":
		documentID, err := providers.ProviderInputString(req.Input, "documentId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, baseURL+"/document/"+url.PathEscape(documentID), http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		record, err := docugenerateObject(payload, "document")
		if err != nil {
			return nil, err
		}

		return map[string]any{"document": docugenerateNormalizeDocument(record)}, nil
	case "docugenerate.update_document":
		documentID, err := providers.ProviderInputString(req.Input, "documentId")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, baseURL+"/document/"+url.PathEscape(documentID), http.MethodPut, map[string]any{"name": name})
		if err != nil {
			return nil, err
		}
		record, err := docugenerateObject(payload, "document")
		if err != nil {
			return nil, err
		}

		return map[string]any{"document": docugenerateNormalizeDocument(record)}, nil
	default:
		documentID, err := providers.ProviderInputString(req.Input, "documentId")
		if err != nil {
			return nil, err
		}
		if _, err := e.request(ctx, headers, apiKey, baseURL+"/document/"+url.PathEscape(documentID), http.MethodDelete, nil); err != nil {
			return nil, err
		}

		return map[string]any{"deleted": true, "documentId": documentID}, nil
	}
}

func (e *DocugenerateExecutor) request(ctx context.Context, headers map[string]string, secret, endpoint, method string, body any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method, URL: endpoint, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := docugenerateErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("docugenerate request failed (%d)", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func docugenerateQuery(query url.Values) string {
	if encoded := query.Encode(); encoded != "" {
		return "?" + encoded
	}

	return ""
}

func docugenerateErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		for _, key := range []string{"message", "error", "detail"} {
			if field, ok := value[key].(string); ok && strings.TrimSpace(field) != "" {
				return field
			}
		}
		if nested, ok := value["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}

	return ""
}

func docugenerateStringSlice(input map[string]any, name string) ([]string, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
		}
		out = append(out, text)
	}

	return out, nil
}

func docugenerateGenerateBody(input map[string]any) (map[string]any, error) {
	templateID, err := providers.ProviderInputString(input, "templateId")
	if err != nil {
		return nil, err
	}
	data, ok := input["data"]
	if !ok || data == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "data is required.")
	}
	switch typed := data.(type) {
	case map[string]any:
	case []any:
		if len(typed) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must not be an empty array.")
		}
		for _, item := range typed {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "data array items must be objects.")
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object or a non-empty array of objects.")
	}
	body := map[string]any{"template_id": templateID, "data": data}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		body["name"] = name
	}
	if outputName := providers.ProviderOptionalString(input, "outputName"); outputName != "" {
		body["output_name"] = outputName
	}
	if outputFormat := providers.ProviderOptionalString(input, "outputFormat"); outputFormat != "" {
		if !docugenerateOutputFormats[outputFormat] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "outputFormat is not supported.")
		}
		body["output_format"] = outputFormat
	}
	if quality, ok, err := providers.ProviderOptionalInt(input, "outputQuality"); err != nil {
		return nil, err
	} else if ok {
		if quality < 1 || quality > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "outputQuality must be between 1 and 100.")
		}
		body["output_quality"] = quality
	}
	for _, name := range []string{"singleFile", "pageBreak"} {
		if value, ok := input[name].(bool); ok {
			target := "single_file"
			if name == "pageBreak" {
				target = "page_break"
			}
			body[target] = value
		} else if input[name] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
		}
	}

	return body, nil
}

func docugenerateArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "docugenerate returned invalid %s JSON", label)
	}

	return items, nil
}

func docugenerateObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "docugenerate returned invalid %s JSON", label)
	}

	return record, nil
}

func docugenerateNormalizeTemplate(record map[string]any) map[string]any {
	var folder any
	if items, ok := record["folder"].([]any); ok {
		folder = items
	}

	return map[string]any{
		"id": docugenerateValueString(record, "id"), "created": docugenerateValueNumber(record, "created"),
		"updated": docugenerateValueNumber(record, "updated"), "name": docugenerateValueString(record, "name"),
		"pageCount":  docugenerateValueNumber(record, "page_count"),
		"delimiters": docugenerateValueObject(record, "delimiters"), "tags": docugenerateValueObject(record, "tags"),
		"filename": docugenerateValueString(record, "filename"), "format": docugenerateValueString(record, "format"),
		"region":            docugenerateValueString(record, "region"),
		"templateUrl":       docugenerateValueString(record, "template_uri"),
		"previewUrl":        docugenerateValueString(record, "preview_uri"),
		"imageUrl":          docugenerateValueString(record, "image_uri"),
		"enhancedSyntax":    docugenerateValueBool(record, "enhanced_syntax"),
		"versioningEnabled": docugenerateValueBool(record, "versioning_enabled"),
		"folder":            folder,
	}
}

func docugenerateNormalizeDocument(record map[string]any) map[string]any {
	return map[string]any{
		"id": docugenerateValueString(record, "id"), "templateId": docugenerateValueString(record, "template_id"),
		"created": docugenerateValueNumber(record, "created"), "name": docugenerateValueString(record, "name"),
		"dataLength": docugenerateValueNumber(record, "data_length"),
		"filename":   docugenerateValueString(record, "filename"), "format": docugenerateValueString(record, "format"),
		"documentUrl": docugenerateValueString(record, "document_uri"),
	}
}

func docugenerateValueString(record map[string]any, key string) any {
	if value, ok := record[key].(string); ok {
		return value
	}

	return nil
}

func docugenerateValueNumber(record map[string]any, key string) any {
	switch value := record[key].(type) {
	case float64:
		return value
	case int:
		return value
	}

	return nil
}

func docugenerateValueBool(record map[string]any, key string) any {
	if value, ok := record[key].(bool); ok {
		return value
	}

	return nil
}

func docugenerateValueObject(record map[string]any, key string) any {
	if value, ok := record[key].(map[string]any); ok {
		return value
	}

	return nil
}
