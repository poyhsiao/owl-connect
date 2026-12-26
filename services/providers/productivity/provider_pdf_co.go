package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pdfCOBaseURL = "https://api.pdf.co"

type pdfCOExecutor struct {
	client  *http.Client
	baseURL string
	upload  providers.TransitUploader
}

func NewPDFCOExecutor(upload providers.TransitUploader) *pdfCOExecutor {
	return &pdfCOExecutor{client: http.DefaultClient, baseURL: pdfCOBaseURL, upload: upload}
}

func (e *pdfCOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PDF.co", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	var body map[string]any
	normalize := true
	var required []string
	switch req.ActionID {
	case "pdf_co.get_account_balance":
		path = "/v1/account/credit/balance"
	case "pdf_co.html_to_pdf":
		path, required = "/v1/pdf/convert/from/html", []string{"html"}
		body = pdfCOBuildHTMLToPDFBody(input)
	case "pdf_co.url_to_pdf":
		path, required = "/v1/pdf/convert/from/url", []string{"url"}
		body = pdfCOBuildURLToPDFBody(input)
	case "pdf_co.get_pdf_info":
		path, required = "/v1/pdf/info", []string{"url"}
		body = pdfCOBuildSourceDocumentBody(input)
		normalize = false
	case "pdf_co.merge_pdfs":
		urls, err := providers.ProviderInputStrings(input, "urls")
		if err != nil || len(urls) < 2 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "urls must include at least two PDF URLs.")
		}
		path = "/v1/pdf/merge"
		body = map[string]any{"url": strings.Join(urls, ", ")}
		for key, value := range pdfCOOptionalSourceOptions(input) {
			body[key] = value
		}
	case "pdf_co.split_pdf":
		path, required = "/v1/pdf/split", []string{"url"}
		body = pdfCOBuildSourceDocumentBody(input)
	case "pdf_co.compress_pdf":
		path, required = "/v2/pdf/compress", []string{"url"}
		body = map[string]any{"async": false}
		pdfCOCopyFields(body, input, map[string]string{"url": "url", "name": "name", "config": "config"})
	case "pdf_co.pdf_to_text":
		path, required = "/v1/pdf/convert/to/text", []string{"url"}
		body = map[string]any{}
		for key, value := range pdfCOBuildSourceDocumentBody(input) {
			body[key] = value
		}
		pdfCOCopyFields(body, input, map[string]string{
			"lang": "lang", "rect": "rect", "unwrap": "unwrap", "lineGrouping": "linegrouping",
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	for _, name := range required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(pdfCOErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if req.ActionID == "pdf_co.get_account_balance" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PDF.co returned invalid account balance JSON.")
		}
		credits := pdfCOFirstNumber(record, "credits", "remainingCredits", "balance")
		return map[string]any{
			"credits": credits,
			"status":  providers.ProviderNullableString(record["status"]),
			"message": providers.ProviderNullableString(record["message"]),
			"raw":     record,
		}, nil
	}
	file, err := pdfCONormalizeFile(payload)
	if err != nil {
		return nil, err
	}
	if !normalize {
		rawRecord := file["raw"].(map[string]any)
		return map[string]any{
			"pageCount":        pdfCOFirstNumber(rawRecord, "pageCount", "pages", "PageCount"),
			"title":            pdfCOFirstString(rawRecord, "title", "Title"),
			"author":           pdfCOFirstString(rawRecord, "author", "Author"),
			"subject":          pdfCOFirstString(rawRecord, "subject", "Subject"),
			"keywords":         pdfCOFirstString(rawRecord, "keywords", "Keywords"),
			"encrypted":        pdfCOFirstBool(rawRecord, "encrypted", "Encrypted"),
			"credits":          file["credits"],
			"remainingCredits": file["remainingCredits"],
			"duration":         file["duration"],
			"status":           file["status"],
			"message":          file["message"],
			"raw":              rawRecord,
		}, nil
	}
	if fileURL, _ := file["url"].(string); fileURL != "" && file["body"] == nil {
		name := pdfCOString(input["name"])
		if name == "" {
			name = pdfCOInferFileName(fileURL)
		}
		file["transitFile"] = pdfTransitDownload(ctx, e.client, e.upload, req.Token, fileURL, name, "PDF.co")
	}
	return file, nil
}

func pdfCONormalizeFile(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PDF.co returned invalid JSON.")
	}
	status := pdfCOString(record["status"])
	if flag, _ := record["error"].(bool); flag || strings.EqualFold(status, "error") {
		message := pdfCOErrorMessage(record, http.StatusBadGateway)
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	body := record["body"]
	if body == nil {
		body = record["text"]
	}
	if body == nil {
		body = record["data"]
	}
	return map[string]any{
		"url":              providers.ProviderNullableString(record["url"]),
		"transitFile":      nil,
		"body":             body,
		"jobId":            providers.ProviderNullableString(record["jobId"]),
		"credits":          pdfCOFirstNumber(record, "credits"),
		"remainingCredits": pdfCOFirstNumber(record, "remainingCredits"),
		"duration":         pdfCOFirstNumber(record, "duration"),
		"status":           providers.ProviderNullableString(record["status"]),
		"message":          providers.ProviderNullableString(record["message"]),
		"raw":              record,
	}, nil
}

func pdfCOErrorMessage(payload any, status int) string {
	for _, key := range []string{"message", "Message", "error", "Error", "detail", "Detail"} {
		if record, ok := payload.(map[string]any); ok {
			if text := pdfCOString(record[key]); text != "" {
				return text
			}
		}
	}
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "PDF.co request failed with HTTP " + strconv.Itoa(status) + "."
}

func pdfCOInferFileName(fileURL string) string {
	parsed, err := url.Parse(fileURL)
	if err == nil {
		parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(parts) > 0 && parts[len(parts)-1] != "" {
			if name, err := url.PathUnescape(parts[len(parts)-1]); err == nil && name != "" {
				return name
			}
		}
	}
	return "pdf-co-output.pdf"
}

func pdfCOBuildHTMLToPDFBody(input map[string]any) map[string]any {
	body := map[string]any{"html": pdfCORequiredString(input, "html"), "async": false}
	pdfCOCopyFields(body, input, map[string]string{"templateId": "templateid", "templateData": "templatedata"})
	for key, value := range pdfCORenderOptions(input) {
		body[key] = value
	}
	return body
}

func pdfCOBuildURLToPDFBody(input map[string]any) map[string]any {
	body := map[string]any{"url": pdfCORequiredString(input, "url"), "async": false}
	pdfCOCopyFields(body, input, map[string]string{"templateData": "templatedata"})
	for key, value := range pdfCORenderOptions(input) {
		body[key] = value
	}
	for key, value := range pdfCOHTTPAuthOptions(input) {
		body[key] = value
	}
	return body
}

func pdfCOBuildSourceDocumentBody(input map[string]any) map[string]any {
	body := map[string]any{"url": pdfCORequiredString(input, "url"), "async": false}
	pdfCOCopyFields(body, input, map[string]string{
		"pages": "pages", "inline": "inline", "password": "password",
	})
	for key, value := range pdfCOOptionalSourceOptions(input) {
		body[key] = value
	}
	return body
}

func pdfCOOptionalSourceOptions(input map[string]any) map[string]any {
	body := map[string]any{}
	pdfCOCopyFields(body, input, map[string]string{
		"name": "name", "timeout": "timeout", "expiration": "expiration", "profiles": "profiles",
	})
	for key, value := range pdfCOHTTPAuthOptions(input) {
		body[key] = value
	}
	return body
}

func pdfCORenderOptions(input map[string]any) map[string]any {
	body := map[string]any{}
	pdfCOCopyFields(body, input, map[string]string{
		"name": "name", "margins": "margins", "paperSize": "papersize", "orientation": "orientation",
		"printBackground": "printbackground", "mediaType": "mediatype", "doNotWaitFullLoad": "donotwaitfullload",
		"header": "header", "footer": "footer", "renderTimeout": "rendertimeout",
		"expiration": "expiration", "profiles": "profiles", "customScript": "customscript",
	})
	return body
}

func pdfCOHTTPAuthOptions(input map[string]any) map[string]any {
	body := map[string]any{}
	pdfCOCopyFields(body, input, map[string]string{"httpUsername": "httpusername", "httpPassword": "httppassword"})
	return body
}

func pdfCOCopyFields(dst, input map[string]any, fields map[string]string) {
	for source, target := range fields {
		value := input[source]
		if text, ok := value.(string); ok {
			value = strings.TrimSpace(text)
			if value == "" {
				continue
			}
		}
		if value != nil {
			dst[target] = value
		}
	}
}

func pdfCORequiredString(input map[string]any, key string) string {
	return pdfCOString(input[key])
}

func pdfCOString(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func pdfCOFirstNumber(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if number, ok := record[key].(float64); ok {
			return number
		}
	}
	return nil
}

func pdfCOFirstString(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if text := pdfCOString(record[key]); text != "" {
			return text
		}
	}
	return nil
}

func pdfCOFirstBool(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if flag, ok := record[key].(bool); ok {
			return flag
		}
	}
	return nil
}
