package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// docraptorBaseURL is the DocRaptor API root.
const docraptorBaseURL = "https://docraptor.com"

// docraptorHostedDocsPath creates a hosted document.
const docraptorHostedDocsPath = "/docs"

// DocRaptorExecutor implements the DocRaptor hosted document action.
type DocRaptorExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDocRaptorExecutor() *DocRaptorExecutor {
	return &DocRaptorExecutor{Client: http.DefaultClient, BaseURL: docraptorBaseURL}
}

func (e *DocRaptorExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return docraptorBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *DocRaptorExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *DocRaptorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "docraptor.create_hosted_document" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "DocRaptor", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	doc, err := docRaptorDocumentRequest(req.Input)
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL() + docraptorHostedDocsPath,
		Body:   map[string]any{"doc": doc},
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, docRaptorErrorMessage(raw))
	}

	payload, err := providers.ProviderJSONObject(raw, "DocRaptor")
	if err != nil {
		return nil, err
	}

	return docRaptorHostedDocument(payload)
}

func docRaptorDocumentRequest(input map[string]any) (map[string]any, error) {
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return nil, err
	}
	documentType, err := providers.ProviderInputString(input, "documentType")
	if err != nil {
		return nil, err
	}
	switch documentType {
	case "pdf", "xls", "xlsx":
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "documentType must be pdf, xls or xlsx.")
	}

	documentContent := providers.ProviderOptionalString(input, "documentContent")
	documentURL := providers.ProviderOptionalString(input, "documentUrl")
	if (documentContent == "") == (documentURL == "") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of documentContent or documentUrl is required.")
	}

	doc := map[string]any{
		"hosted": true,
		"name":   name,
		"type":   documentType,
	}
	if documentContent != "" {
		doc["document_content"] = documentContent
	}
	if documentURL != "" {
		normalized, err := docRaptorPublicURL(documentURL, "documentUrl")
		if err != nil {
			return nil, err
		}
		doc["document_url"] = normalized
	}

	for _, field := range []struct {
		input string
		body  string
	}{
		{"pipeline", "pipeline"},
		{"tag", "tag"},
		{"strict", "strict"},
		{"hostedExpiresAt", "hosted_expires_at"},
	} {
		if value := providers.ProviderOptionalString(input, field.input); value != "" {
			doc[field.body] = value
		}
	}
	if value := providers.ProviderOptionalString(input, "referrer"); value != "" {
		normalized, err := docRaptorPublicURL(value, "referrer")
		if err != nil {
			return nil, err
		}
		doc["referrer"] = normalized
	}
	for _, field := range []struct {
		input string
		body  string
	}{
		{"test", "test"},
		{"javascript", "javascript"},
	} {
		if value, ok := input[field.input].(bool); ok {
			doc[field.body] = value
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "hostedDownloadLimit"); err != nil {
		return nil, err
	} else if ok {
		if value <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "hostedDownloadLimit must be a positive integer.")
		}
		doc["hosted_download_limit"] = value
	}
	if princeOptions, ok := input["princeOptions"].(map[string]any); ok {
		doc["prince_options"] = princeOptions
	}

	return doc, nil
}

func docRaptorPublicURL(value, field string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a public HTTP or HTTPS URL.", field)
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must use https.", field)
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must not include credentials.", field)
	}

	return parsed.String(), nil
}

func docRaptorHostedDocument(payload map[string]any) (map[string]any, error) {
	nested := payload
	if data, ok := payload["data"].(map[string]any); ok {
		nested = data
	} else if doc, ok := payload["doc"].(map[string]any); ok {
		nested = doc
	}

	documentURL := docRaptorFirstString(
		nested["document_url"], nested["download_url"], nested["url"], nested["DownloadUrl"],
		payload["document_url"], payload["download_url"], payload["url"],
	)
	if documentURL == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DocRaptor response did not include a hosted document URL.")
	}

	var documentID any
	if id := docRaptorFirstString(nested["id"], nested["document_id"], payload["id"]); id != "" {
		documentID = id
	}

	return map[string]any{
		"documentUrl":   documentURL,
		"documentId":    documentID,
		"numberOfPages": docRaptorFirstInt(nested["number_of_pages"], nested["numberOfPages"], payload["number_of_pages"]),
	}, nil
}

func docRaptorFirstString(values ...any) string {
	for _, value := range values {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func docRaptorFirstInt(values ...any) any {
	for _, value := range values {
		switch number := value.(type) {
		case float64:
			return number
		case int:
			return number
		}
	}

	return nil
}

func docRaptorErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil || payload == nil {
		return ""
	}
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	return docRaptorFirstString(record["error"], record["message"], record["error_message"], record["title"])
}
