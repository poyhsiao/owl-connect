package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/models"
)

const (
	docsend2PDFBaseURL     = "https://docsend2pdf.com/api"
	docsend2PDFConvertPath = "/convert"
	docsend2PDFMimeType    = "application/pdf"
	docsend2PDFMaxBytes    = MaxFileBytes
)

// docsend2PDFExecutor converts a DocSend document URL to PDF and delivers the
// bytes through transit storage, or inline as base64 when explicitly requested.
type docsend2PDFExecutor struct {
	client   *http.Client
	baseURL  string
	maxBytes int
	// upload stores the converted PDF in transit storage; tests replace it.
	upload func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error)
}

func newDocsend2PDFExecutor() *docsend2PDFExecutor {
	return &docsend2PDFExecutor{client: http.DefaultClient, baseURL: docsend2PDFBaseURL, maxBytes: docsend2PDFMaxBytes}
}

func (e *docsend2PDFExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	if req.ActionID != "docsend_2_pdf.convert" {
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target, err := docsend2PDFURL(req.Input["url"])
	if err != nil {
		return nil, err
	}
	body := map[string]any{"url": target}
	for _, name := range []string{"email", "passcode"} {
		if value := providerOptionalString(req.Input, name); value != "" {
			body[name] = value
		}
	}

	returnPDFBase64, _ := req.Input["returnPdfBase64"].(bool)
	upload := e.upload
	if !returnPDFBase64 && upload == nil {
		if req.Token == nil {
			return nil, runtimeErr(ErrPolicyDenied, "Transit file storage is not enabled.")
		}
		upload = func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			return From(ctx).Files.UploadTransit(ctx, token, filename, body, mimeType)
		}
	}

	header := http.Header{}
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:         http.MethodPost,
		URL:            e.baseURL + docsend2PDFConvertPath,
		Body:           body,
		Headers:        map[string]string{"accept": "application/pdf, application/json"},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, docsend2PDFStatusError(raw, status)
	}

	contentType := header.Get("content-type")
	if !strings.Contains(strings.ToLower(contentType), docsend2PDFMimeType) {
		return nil, runtimeErr(ErrProviderRequest, "Docsend2pdf convert returned unexpected content type %s.", contentType)
	}
	if e.maxBytes > 0 && len(raw) > e.maxBytes {
		return nil, runtimeErr(ErrFileTooLarge, "The converted PDF exceeded %d bytes.", e.maxBytes)
	}
	if len(raw) == 0 {
		return nil, runtimeErr(ErrProviderRequest, "Docsend2pdf convert returned an empty PDF.")
	}

	name := docsend2PDFName(req.Input["outputName"], header.Get("content-disposition"))
	pdf := map[string]any{"name": name, "mimetype": docsend2PDFMimeType}
	if returnPDFBase64 {
		pdf["base64"] = base64.StdEncoding.EncodeToString(raw)
	} else {
		record, err := upload(ctx, req.Token, name, raw, docsend2PDFMimeType)
		if err != nil {
			return nil, err
		}
		pdf["name"] = record.Filename
		pdf["downloadUrl"] = "/v1/files/" + strconv.FormatInt(record.ID, 10)
	}

	contentLength := len(raw)
	if value, ok := docsend2PDFHeaderInteger(header, "content-length"); ok {
		contentLength = int(value)
	}

	return map[string]any{
		"succeeded":     true,
		"contentType":   docsend2PDFMimeType,
		"contentLength": contentLength,
		"rateLimit":     docsend2PDFRateLimit(header),
		"pdf":           pdf,
	}, nil
}

// docsend2PDFURL validates the DocSend document URL sent to the converter.
func docsend2PDFURL(value any) (string, error) {
	text, ok := value.(string)
	text = strings.TrimSpace(text)
	if !ok || text == "" {
		return "", runtimeErr(ErrInvalidInput, "url is required")
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", runtimeErr(ErrInvalidInput, "url must be an absolute URL")
	}
	if parsed.Scheme != "https" {
		return "", runtimeErr(ErrInvalidInput, "url must use https")
	}
	if parsed.User != nil {
		return "", runtimeErr(ErrInvalidInput, "url must not include credentials")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "docsend.com" && !strings.HasSuffix(host, ".docsend.com") {
		return "", runtimeErr(ErrInvalidInput, "url must be a docsend.com URL")
	}

	return parsed.String(), nil
}

func docsend2PDFStatusError(raw []byte, status int) error {
	if status < http.StatusBadRequest {
		status = http.StatusBadGateway
	}

	return providerStatusError(status, docsend2PDFErrorMessage(raw, status))
}

func docsend2PDFErrorMessage(raw []byte, status int) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		if statusText := http.StatusText(status); statusText != "" {
			return statusText
		}

		return fmt.Sprintf("Docsend2pdf request failed with %d", status)
	}

	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		if record, ok := payload.(map[string]any); ok {
			for _, field := range []string{"error", "message"} {
				if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
					return strings.TrimSpace(message)
				}
			}
		}
	}
	if len(text) > 500 {
		text = text[:500]
	}

	return text
}

func docsend2PDFHeaderInteger(header http.Header, name string) (int64, bool) {
	text := strings.TrimSpace(header.Get(name))
	if text == "" {
		return 0, false
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false
	}

	return value, true
}

func docsend2PDFRateLimit(header http.Header) map[string]any {
	rateLimit := map[string]any{}
	for name, key := range map[string]string{
		"x-ratelimit-limit":     "limit",
		"x-ratelimit-remaining": "remaining",
		"x-ratelimit-reset":     "reset",
		"retry-after":           "retryAfter",
	} {
		if value, ok := docsend2PDFHeaderInteger(header, name); ok {
			rateLimit[key] = value
		}
	}

	return rateLimit
}

func docsend2PDFName(outputName any, disposition string) string {
	if text, ok := outputName.(string); ok && strings.TrimSpace(text) != "" {
		return docsend2PDFNormalizeName(text)
	}

	return docsend2PDFNormalizeName(docsend2PDFDispositionFilename(disposition))
}

func docsend2PDFDispositionFilename(disposition string) string {
	for _, segment := range strings.Split(disposition, ";") {
		trimmed := strings.TrimSpace(segment)
		if !strings.HasPrefix(strings.ToLower(trimmed), "filename=") {
			continue
		}
		value := strings.TrimSpace(trimmed[len("filename="):])
		if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
			value = value[1 : len(value)-1]
		}
		if value != "" {
			return value
		}
	}

	return ""
}

func docsend2PDFNormalizeName(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		trimmed = "docsend.pdf"
	}
	if strings.HasSuffix(strings.ToLower(trimmed), ".pdf") {
		return trimmed
	}

	return trimmed + ".pdf"
}
