package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const pdfVectorBaseURL = "https://global.pdfvector.com/api"

type pdfVectorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPDFVectorExecutor() *pdfVectorExecutor {
	return &pdfVectorExecutor{client: http.DefaultClient, baseURL: pdfVectorBaseURL}
}

var pdfVectorPaths = map[string]string{
	"pdf_vector.parse_document":   "/document/parse",
	"pdf_vector.ask_document":     "/document/ask",
	"pdf_vector.extract_document": "/document/extract",
}

func (e *pdfVectorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := pdfVectorPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PDF Vector", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	target, err := providers.ProviderInputString(input, "documentUrl")
	if err != nil {
		return nil, err
	}
	if req.ActionID == "pdf_vector.ask_document" {
		if _, err := providers.ProviderInputString(input, "question"); err != nil {
			return nil, err
		}
	}
	if req.ActionID == "pdf_vector.extract_document" {
		if _, err := providers.ProviderInputString(input, "prompt"); err != nil {
			return nil, err
		}
		if _, ok := input["schema"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "schema must be an object.")
		}
	}
	body := map[string]any{"url": target}
	for _, key := range []string{"model", "includePages", "question", "prompt", "schema"} {
		if value := input[key]; value != nil {
			body[key] = value
		}
	}
	headers := map[string]string{
		"Authorization":      auth.HeaderValue,
		"x-pdfvector-source": "oomol-connector",
	}
	if documentID := providers.ProviderOptionalString(input, "documentId"); documentID != "" {
		headers["x-pdfvector-document-id"] = documentID
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(pdfVectorErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func pdfVectorErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "PDF Vector request failed with HTTP " + http.StatusText(status) + "."
}
