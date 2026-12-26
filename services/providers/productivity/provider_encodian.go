package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const encodianAPIBaseURL = "https://api.apps-encodian.com"

type encodianExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEncodianExecutor() *encodianExecutor {
	return &encodianExecutor{client: http.DefaultClient, baseURL: encodianAPIBaseURL}
}

func encodianResolveBaseURL(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return encodianAPIBaseURL, nil
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiBaseUrl must be a valid https URL without credentials.")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "api.apps-encodian.com" && !strings.HasSuffix(host, ".apps-encodian.com") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiBaseUrl must use an Encodian apps-encodian.com API host.")
	}

	return parsed.Scheme + "://" + parsed.Host, nil
}

func (e *encodianExecutor) resolveCredential(credentials string) (string, string, error) {
	var credential struct {
		APIKey     string `json:"apiKey"`
		APIBaseURL string `json:"apiBaseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Encodian Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Encodian Connection credential needs an apiKey.")
	}
	base, err := encodianResolveBaseURL(credential.APIBaseURL)
	if err != nil {
		return "", "", err
	}

	return apiKey, base, nil
}

func encodianError(raw []byte, record map[string]any, status int) error {
	message := providers.ProviderJSONErrorMessage(raw, "HttpStatusMessage", "httpStatusMessage", "message", "Message")
	if message == "" {
		for _, key := range []string{"Errors", "errors"} {
			if errors, ok := record[key].([]any); ok {
				for _, item := range errors {
					if text, ok := item.(string); ok && text != "" {
						message = text
						break
					}
				}
			}
		}
	}
	if message == "" {
		message = "Encodian request failed."
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}
	}
	if status < 400 {
		status = 502
	}

	return &contract.RuntimeError{Code: "provider_error", Status: status, Message: message}
}

func (e *encodianExecutor) request(ctx context.Context, apiKey, path string, body map[string]any) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: e.baseURL + path, Body: body,
		Headers: map[string]string{"X-ApiKey": apiKey, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	record, jsonErr := providers.ProviderJSONObject(raw, "Encodian")
	if status < 200 || status >= 300 {
		if jsonErr != nil {
			message := providers.ProviderJSONErrorMessage(raw, "HttpStatusMessage", "message", "Message")
			if message == "" {
				message = strings.TrimSpace(string(raw))
			}
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
		}
		return nil, providers.ProviderRedactError(encodianError(raw, record, status), apiKey)
	}
	if jsonErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Encodian response was not a JSON object.")
	}

	return record, nil
}

func encodianErrors(record map[string]any) []string {
	out := []string{}
	for _, key := range []string{"Errors", "errors"} {
		if items, ok := record[key].([]any); ok {
			for _, item := range items {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					out = append(out, text)
				}
			}
		}
	}

	return out
}

func encodianFirstString(record map[string]any, keys ...string) string {
	for _, key := range keys {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func encodianFileResult(record map[string]any) (map[string]any, error) {
	fileContent := encodianFirstString(record, "FileContent", "fileContent")
	status := encodianFirstString(record, "OperationStatus", "operationStatus")
	errors := encodianErrors(record)
	if fileContent == "" {
		if status == "Queued" || status == "Pending" || status == "InProgress" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Encodian returned queued operation status without final output.")
		}
		message := "Encodian response did not include file output."
		if len(errors) > 0 {
			message = errors[0]
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	result := map[string]any{
		"filename":        encodianFirstString(record, "Filename", "filename"),
		"fileContent":     fileContent,
		"operationId":     encodianFirstString(record, "OperationId", "operationId"),
		"operationStatus": status,
		"errors":          errors,
	}

	return result, nil
}

func encodianCompact(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func (e *encodianExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, _, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	var path string
	var body map[string]any

	switch req.ActionID {
	case "encodian.compress_pdf":
		content, err := providers.ProviderInputString(input, "fileContent")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"fileContent": content}
		for name, field := range map[string]string{
			"compressImages": "compressImages", "imageQuality": "imageQuality", "maxResolution": "maxResolution",
			"resizeImages": "resizeImages", "removePrivateInfo": "removePrivateInfo",
			"removeUnusedObjects": "removeUnusedObjects", "removeUnusedStreams": "removeUnusedStreams",
			"linkDuplicateStreams": "linkDuplicateStreams", "allowReusePageContent": "allowReusePageContent",
			"unembedFonts": "unembedFonts", "flattenAnnotations": "flattenAnnotations",
			"deleteAnnotations": "deleteAnnotations", "flattenFields": "flattenFields",
		} {
			if value, ok := input[name]; ok && value != nil {
				body[field] = value
			}
		}
		path = "/api/v1/Core/CompressPdf"
	case "encodian.extract_pdf_pages":
		content, err := providers.ProviderInputString(input, "fileContent")
		if err != nil {
			return nil, err
		}
		pageNumbers := providers.ProviderOptionalString(input, "pageNumbers")
		startPage, hasStart, err := providers.ProviderOptionalInt(input, "startPage")
		if err != nil {
			return nil, err
		}
		endPage, hasEnd, err := providers.ProviderOptionalInt(input, "endPage")
		if err != nil {
			return nil, err
		}
		if pageNumbers == "" && !hasStart {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageNumbers or startPage is required.")
		}
		if pageNumbers != "" && (hasStart || hasEnd) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageNumbers cannot be combined with startPage or endPage.")
		}
		if hasEnd && !hasStart {
			return nil, contract.Errorf(contract.ErrInvalidInput, "startPage is required when endPage is provided.")
		}
		body = map[string]any{"fileContent": content}
		if pageNumbers != "" {
			body["pageNumbers"] = pageNumbers
		}
		if hasStart {
			body["StartPage"] = startPage
		}
		if hasEnd {
			body["EndPage"] = endPage
		}
		path = "/api/v1/Core/ExtractPdfPages"
	case "encodian.get_pdf_text_layer":
		fileName, err := providers.ProviderInputString(input, "fileName")
		if err != nil {
			return nil, err
		}
		content, err := providers.ProviderInputString(input, "fileContent")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"FileName": fileName, "FileContent": content, "FinalOperation": true}
		if value, ok, err := providers.ProviderOptionalInt(input, "startPage"); err != nil {
			return nil, err
		} else if ok {
			body["StartPage"] = value
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "endPage"); err != nil {
			return nil, err
		} else if ok {
			body["EndPage"] = value
		}
		if value := providers.ProviderOptionalString(input, "textEncodingType"); value != "" {
			body["TextEncodingType"] = value
		}
		path = "/api/v1/Core/GetPdfTextLayer"
	case "encodian.secure_pdf_document":
		fileName, err := providers.ProviderInputString(input, "fileName")
		if err != nil {
			return nil, err
		}
		content, err := providers.ProviderInputString(input, "fileContent")
		if err != nil {
			return nil, err
		}
		userPassword := providers.ProviderOptionalString(input, "userPassword")
		adminPassword := providers.ProviderOptionalString(input, "adminPassword")
		if userPassword == "" && adminPassword == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "userPassword or adminPassword is required.")
		}
		body = map[string]any{
			"FileName": fileName, "fileContent": content, "FinalOperation": true,
			"userPassword": userPassword, "adminPassword": adminPassword,
		}
		for name, field := range map[string]string{
			"pdfPrivileges": "pdfPrivileges", "cryptoAlgorithm": "cryptoAlgorithm",
			"pdfPrivilegesAllowAssembly": "pdfPrivilegesAllowAssembly", "pdfPrivilegesAllowCopy": "pdfPrivilegesAllowCopy",
			"pdfPrivilegesAllowFillIn": "pdfPrivilegesAllowFillIn", "pdfPrivilegesAllowPrint": "pdfPrivilegesAllowPrint",
			"pdfPrivilegesAllowScreenReaders":     "pdfPrivilegesAllowScreenReaders",
			"pdfPrivilegesAllowModifyContents":    "pdfPrivilegesAllowModifyContents",
			"pdfPrivilegesAllowModifyAnnotations": "pdfPrivilegesAllowModifyAnnotations",
		} {
			if value, ok := input[name]; ok && value != nil {
				body[field] = value
			}
		}
		path = "/api/v1/Core/SecurePdfDocument"
	case "encodian.unlock_pdf_document":
		fileName, err := providers.ProviderInputString(input, "fileName")
		if err != nil {
			return nil, err
		}
		content, err := providers.ProviderInputString(input, "fileContent")
		if err != nil {
			return nil, err
		}
		password, err := providers.ProviderInputString(input, "password")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"FileName": fileName, "fileContent": content, "password": password, "FinalOperation": true}
		path = "/api/v1/Core/UnlockPdfDocument"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Encodian action %q.", req.ActionID)
	}

	body = encodianCompact(body)
	record, err := e.request(ctx, apiKey, path, body)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "encodian.get_pdf_text_layer" {
		textLayer := encodianFirstString(record, "TextLayer", "textLayer")
		if textLayer == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Encodian response did not include text output.")
		}

		return map[string]any{
			"textLayer":       textLayer,
			"filename":        encodianFirstString(record, "Filename", "filename"),
			"operationId":     encodianFirstString(record, "OperationId", "operationId"),
			"operationStatus": encodianFirstString(record, "OperationStatus", "operationStatus"),
			"errors":          encodianErrors(record),
		}, nil
	}

	return encodianFileResult(record)
}

type encodianProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEncodianProxy() *encodianProxy {
	return &encodianProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: encodianAPIBaseURL,
	}
}

func (p *encodianProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, _, err := (&encodianExecutor{}).resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string { return map[string]string{"X-ApiKey": apiKey} }
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
