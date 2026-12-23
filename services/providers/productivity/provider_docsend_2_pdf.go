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

const (
	docsend2PdfConvertURL     = "https://docsend2pdf.com/api/convert"
	docsend2PdfMimeType       = "application/pdf"
	docsend2PdfInlineMaxBytes = 20 << 20
)

// docsend2PdfExecutor converts one DocSend document URL into PDF bytes and
// stores the result in transit storage, or returns it inline as base64.
type docsend2PdfExecutor struct {
	client     *http.Client
	convertURL string
	// upload stores the converted PDF in transit storage; tests replace it.
	upload providers.TransitUploader
	// AllowPrivateNetwork disables the public-target check for the DocSend URL.
	AllowPrivateNetwork bool
}

func NewDocsend2PdfExecutor(upload providers.TransitUploader) *docsend2PdfExecutor {
	return &docsend2PdfExecutor{
		client:              http.DefaultClient,
		convertURL:          docsend2PdfConvertURL,
		upload:              upload,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

func (e *docsend2PdfExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "docsend_2_pdf.convert" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	return e.convert(ctx, req)
}

func (e *docsend2PdfExecutor) convert(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	returnBase64, _ := req.Input["returnPdfBase64"].(bool)
	limit := int64(contract.MaxFileBytes)
	if returnBase64 {
		limit = docsend2PdfInlineMaxBytes
	} else if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled; set returnPdfBase64=true to return PDF bytes inline.")
	}

	target, err := e.docSendURL(req.Input["url"])
	if err != nil {
		return nil, err
	}

	body := map[string]any{"url": target}
	for _, name := range []string{"email", "passcode"} {
		if value := providers.ProviderOptionalString(req.Input, name); value != "" {
			body[name] = value
		}
	}

	header := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           http.MethodPost,
		URL:              e.convertURL,
		Body:             body,
		Headers:          map[string]string{"accept": "application/pdf, application/json"},
		ResponseHeader:   &header,
		MaxResponseBytes: limit,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, docsend2PdfErrorMessage(raw, status))
	}
	contentType := header.Get("content-type")
	if contentType == "" {
		contentType = docsend2PdfMimeType
	}
	if !strings.Contains(strings.ToLower(contentType), docsend2PdfMimeType) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Docsend2pdf convert returned unexpected content type %s.", contentType)
	}
	if len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Docsend2pdf convert returned an empty PDF.")
	}

	name := docsend2PdfFilename(header.Get("content-disposition"))
	if value, ok := req.Input["outputName"].(string); ok && strings.TrimSpace(value) != "" {
		name = value
	}
	name = docsend2PdfName(name)

	pdf := map[string]any{"name": name, "mimetype": docsend2PdfMimeType}
	if returnBase64 {
		pdf["base64"] = base64.StdEncoding.EncodeToString(raw)
	} else {
		record, err := e.upload(ctx, req.Token, name, raw, docsend2PdfMimeType)
		if err != nil {
			return nil, err
		}
		pdf["name"] = record.Filename
		pdf["downloadUrl"] = "/v1/files/" + strconv.FormatInt(record.ID, 10)
	}

	return map[string]any{
		"succeeded":     true,
		"contentType":   docsend2PdfMimeType,
		"contentLength": docsend2PdfContentLength(header, len(raw)),
		"rateLimit":     docsend2PdfRateLimit(header),
		"pdf":           pdf,
	}, nil
}

// docSendURL accepts only an https DocSend document URL without credentials.
func (e *docsend2PdfExecutor) docSendURL(value any) (string, error) {
	text, _ := value.(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url is required.")
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be an absolute https URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must not include credentials.")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "docsend.com" && !strings.HasSuffix(host, ".docsend.com") {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be a docsend.com URL.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(host); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "url must not target a private address.")
		}
	}

	return parsed.String(), nil
}

func docsend2PdfName(value string) string {
	name := strings.TrimSpace(value)
	if name == "" {
		name = "docsend.pdf"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".pdf") {
		name += ".pdf"
	}

	return name
}

func docsend2PdfFilename(disposition string) string {
	for _, segment := range strings.Split(disposition, ";") {
		trimmed := strings.TrimSpace(segment)
		if !strings.HasPrefix(strings.ToLower(trimmed), "filename=") {
			continue
		}
		name := strings.TrimSpace(trimmed[len("filename="):])
		if len(name) >= 2 && strings.HasPrefix(name, `"`) && strings.HasSuffix(name, `"`) {
			name = name[1 : len(name)-1]
		}
		if name != "" {
			return name
		}
	}

	return "docsend.pdf"
}

func docsend2PdfContentLength(header http.Header, size int) int64 {
	if value, ok := docsend2PdfHeaderInt(header, "content-length"); ok {
		return value
	}

	return int64(size)
}

func docsend2PdfRateLimit(header http.Header) map[string]any {
	out := map[string]any{}
	for headerName, fieldName := range map[string]string{
		"x-ratelimit-limit":     "limit",
		"x-ratelimit-remaining": "remaining",
		"x-ratelimit-reset":     "reset",
		"retry-after":           "retryAfter",
	} {
		if value, ok := docsend2PdfHeaderInt(header, headerName); ok {
			out[fieldName] = value
		}
	}

	return out
}

func docsend2PdfHeaderInt(header http.Header, name string) (int64, bool) {
	value := strings.TrimSpace(header.Get(name))
	if value == "" {
		return 0, false
	}
	number, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, false
	}

	return number, true
}

func docsend2PdfErrorMessage(raw []byte, status int) string {
	if payload, err := providers.ProviderJSONValue(raw); err == nil {
		if record, ok := payload.(map[string]any); ok {
			for _, name := range []string{"error", "message"} {
				if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		if len(text) > 500 {
			text = text[:500]
		}
		return text
	}
	if text := http.StatusText(status); text != "" {
		return text
	}

	return "Docsend2pdf request failed."
}
