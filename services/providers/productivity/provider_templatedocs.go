package productivity

import (
	"context"
	"net/http"
	"path"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const templatedocsBaseURL = "https://templatedocs.io/api"

type templatedocsExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewTemplateDocsExecutor(upload providers.TransitUploader) *templatedocsExecutor {
	return &templatedocsExecutor{client: http.DefaultClient, baseURL: templatedocsBaseURL, upload: upload}
}

func (e *templatedocsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "TemplateDocs", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method, urlPath string
	var body any
	switch req.ActionID {
	case "templatedocs.list_templates":
		urlPath = "/v1/templates"
		if page, ok, err := providers.ProviderOptionalInt(input, "pageIndex"); err != nil {
			return nil, err
		} else if ok {
			urlPath += "?pageIndex=" + strconv.Itoa(page)
		}
	case "templatedocs.get_template", "templatedocs.update_template", "templatedocs.delete_template", "templatedocs.generate_document":
		templateID, err := providers.ProviderInputString(input, "templateId")
		if err != nil {
			return nil, err
		}
		urlPath = "/v1/templates/" + providers.JSEncode(templateID)
		switch req.ActionID {
		case "templatedocs.update_template":
			name := strings.TrimSpace(providers.ProviderOptionalString(input, "name"))
			allow, hasAllow, err := providers.OptionalBool(input, "allowGenerationWithWarnings")
			if err != nil {
				return nil, err
			}
			if name == "" && !hasAllow {
				return nil, contract.Errorf(contract.ErrInvalidInput, "name or allowGenerationWithWarnings is required.")
			}
			method, body = http.MethodPatch, map[string]any{}
			if name != "" {
				body.(map[string]any)["name"] = name
			}
			if hasAllow {
				body.(map[string]any)["options"] = map[string]any{"allowGenerationWithWarnings": allow}
			}
		case "templatedocs.delete_template":
			method = http.MethodDelete
		case "templatedocs.generate_document":
			urlPath += "/generate"
			data, ok := input["data"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
			}
			format := providers.ProviderOptionalString(input, "format")
			if format == "" {
				format = "docx"
			}
			if format != "docx" && format != "pdf" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "format must be docx or pdf.")
			}
			output := map[string]any{"format": format}
			if filename := strings.TrimSpace(providers.ProviderOptionalString(input, "filename")); filename != "" {
				output["filename"] = filename
			}
			if email, ok := input["email"].(map[string]any); ok {
				output["email"] = email
			}
			method, body = http.MethodPost, map[string]any{"data": data, "output": output}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}

	headers := map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + urlPath,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderErrorDetail(raw, status)), secret)
	}

	if req.ActionID == "templatedocs.generate_document" {
		return e.storeGeneratedDocument(ctx, req, raw, secret)
	}
	if method == http.MethodPatch || method == http.MethodDelete {
		return map[string]any{"success": true}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return value, nil
}

func (e *templatedocsExecutor) storeGeneratedDocument(ctx context.Context, req contract.ExecuteRequest, raw []byte, secret string) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	if len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TemplateDocs returned an empty document.")
	}
	format := providers.ProviderOptionalString(req.Input, "format")
	if format == "" {
		format = "docx"
	}
	name := templatedocsFileName(providers.ProviderOptionalString(req.Input, "filename"), format)
	mimeType := "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	if format == "pdf" {
		mimeType = "application/pdf"
	}
	record, err := e.upload(ctx, req.Token, name, raw, mimeType)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return map[string]any{"document": map[string]any{
		"name":        record.Filename,
		"mimeType":    mimeType,
		"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
		"sizeBytes":   record.Size,
	}}, nil
}

func templatedocsFileName(requested, format string) string {
	trimmed := strings.TrimSpace(requested)
	if trimmed == "" {
		return "templatedocs-document." + format
	}
	base := path.Base(strings.ReplaceAll(trimmed, "\\", "/"))
	if strings.HasSuffix(strings.ToLower(base), "."+format) {
		return base
	}
	return base + "." + format
}
