package productivity

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	api2pdfBaseURL           = "https://v2.api2pdf.com"
	api2pdfMarkdownToPDFPath = "/chrome/pdf/markdown"
)

// API2PDFExecutor implements the API2PDF markdown-to-PDF action. API2PDF
// returns JSON with a temporary pdfUrl, so no PDF bytes transit the runtime.
type API2PDFExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewAPI2PDFExecutor() *API2PDFExecutor {
	return &API2PDFExecutor{}
}

func (e *API2PDFExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return api2pdfBaseURL
}

func (e *API2PDFExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *API2PDFExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "api2pdf.markdown_to_pdf" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "API2PDF", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	markdown, err := providers.ProviderInputString(req.Input, "markdown")
	if err != nil {
		return nil, err
	}

	body := map[string]any{"markdown": strings.TrimSpace(markdown)}
	if fileName := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "fileName")); fileName != "" {
		body["fileName"] = fileName
	}
	if inline, ok := req.Input["inline"].(bool); ok {
		body["inline"] = inline
	}
	if options, ok := req.Input["options"].(map[string]any); ok {
		body["options"] = options
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL() + api2pdfMarkdownToPDFPath,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload := api2pdfPayload(raw)
	if status < 200 || status >= 300 {
		return nil, api2pdfStatusError(status, api2pdfErrorMessage(payload))
	}

	return api2pdfNormalizeMarkdownToPDF(payload)
}

// api2pdfPayload keeps a non-JSON upstream body as text so error messages are
// not lost, matching the reference executor.
func api2pdfPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func api2pdfStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = http.StatusText(status)
	}
	if message == "" {
		message = "API2PDF request failed"
	}

	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func api2pdfErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	data, _ := record["data"].(map[string]any)

	for _, source := range []map[string]any{record, data} {
		for _, field := range []string{"message", "Message", "error", "Error", "detail", "Detail", "title", "Title"} {
			if text := api2pdfOptionalString(source[field]); text != "" {
				return text
			}
		}
	}

	return ""
}

func api2pdfNormalizeMarkdownToPDF(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "API2PDF returned invalid JSON.")
	}

	data := record
	if nested, ok := record["data"].(map[string]any); ok {
		data = nested
	}

	pdfURL := api2pdfFirstString(data["pdf"], data["Pdf"], data["fileUrl"], data["FileUrl"])
	success, hasSuccess := api2pdfFirstBool(data["success"], data["Success"], record["successful"], record["Successful"])
	if !hasSuccess {
		success = pdfURL != ""
	}
	message := api2pdfErrorMessage(record)

	if !success {
		if message == "" {
			message = "API2PDF markdown conversion failed"
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	if pdfURL == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "API2PDF markdown response did not include a pdf url.")
	}

	var normalizedError any
	if message != "" {
		normalizedError = message
	}

	return map[string]any{
		"pdfUrl":     pdfURL,
		"success":    success,
		"responseId": api2pdfNullableString(data["responseId"], data["ResponseId"]),
		"cost":       api2pdfNullableNumber(data["cost"], data["Cost"]),
		"mbIn":       api2pdfNullableNumber(data["mbIn"], data["MbIn"]),
		"mbOut":      api2pdfNullableNumber(data["mbOut"], data["MbOut"]),
		"seconds":    api2pdfNullableNumber(data["seconds"], data["Seconds"]),
		"error":      normalizedError,
	}, nil
}

func api2pdfOptionalString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func api2pdfFirstString(values ...any) string {
	for _, value := range values {
		if text := api2pdfOptionalString(value); text != "" {
			return text
		}
	}

	return ""
}

func api2pdfFirstBool(values ...any) (bool, bool) {
	for _, value := range values {
		if flag, ok := value.(bool); ok {
			return flag, true
		}
	}

	return false, false
}

func api2pdfNullableString(values ...any) any {
	if text := api2pdfFirstString(values...); text != "" {
		return text
	}

	return nil
}

func api2pdfNullableNumber(values ...any) any {
	for _, value := range values {
		switch number := value.(type) {
		case float64:
			if !math.IsNaN(number) && !math.IsInf(number, 0) {
				return number
			}
		case int:
			return number
		}
	}

	return nil
}
