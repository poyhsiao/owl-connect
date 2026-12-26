package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const convertapiAPIBaseURL = "https://v2.convertapi.com"

type convertapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewConvertapiExecutor() *convertapiExecutor {
	return &convertapiExecutor{client: http.DefaultClient, baseURL: convertapiAPIBaseURL}
}

func (e *convertapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "convertapi.convert_pdf_to_docx" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ConvertAPI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	fileURL, err := providers.ProviderInputString(req.Input, "fileUrl")
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(fileURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be a public HTTP(S) URL.")
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be a public HTTP(S) URL.")
	}

	form := url.Values{"File": {fileURL}, "StoreFile": {"true"}}
	for name, key := range map[string]string{
		"FileName": "fileName", "Timeout": "timeout", "Password": "password",
		"PageRange": "pageRange", "Layout": "layout", "OcrMode": "ocrMode",
		"OcrLanguage": "ocrLanguage", "OcrEngine": "ocrEngine", "Annotations": "annotations",
	} {
		if value, exists := req.Input[key]; exists && value != nil {
			form.Set(name, providers.ProviderStringValue(value))
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + "/convert/pdf/to/docx",
		Form:    form,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := convertapiDecode(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ConvertAPI response must be a JSON object.")
	}
	items, ok := record["Files"].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ConvertAPI response did not include files.")
	}
	files := make([]any, 0, len(items))
	for _, item := range items {
		file, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out := map[string]any{}
		for field, key := range map[string]string{
			"fileName": "FileName", "fileExt": "FileExt", "fileId": "FileId", "url": "Url",
		} {
			if value, exists := file[key]; exists {
				out[field] = value
			}
		}
		if size, ok, err := providers.ProviderOptionalInt(file, "FileSize"); err == nil && ok {
			out["fileSize"] = size
		}
		files = append(files, out)
	}
	if len(files) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ConvertAPI response did not include files.")
	}
	result := map[string]any{"files": files}
	if cost, ok, err := providers.ProviderOptionalInt(record, "ConversionCost"); err == nil && ok {
		result["conversionCost"] = cost
	}
	return result, nil
}

func convertapiDecode(raw []byte) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, strings.TrimSpace(string(raw))
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"Message", "message"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
