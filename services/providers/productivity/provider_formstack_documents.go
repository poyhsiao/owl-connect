package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const formstackDocumentsAPIBaseURL = "https://www.webmerge.me/api"

type formstackDocumentsCredential struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
}

// formstackDocumentsExecutor implements the Formstack Documents actions, the
// credential identity query, and the Formstack Documents proxy.
type formstackDocumentsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFormstackDocumentsExecutor() *formstackDocumentsExecutor {
	return &formstackDocumentsExecutor{client: http.DefaultClient, baseURL: formstackDocumentsAPIBaseURL}
}

func (e *formstackDocumentsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readFormstackDocumentsCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "formstack_documents.list_documents":
		query := url.Values{}
		for field, name := range map[string]string{"search": "search", "folder": "folder"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, field)); value != "" {
				query.Set(name, value)
			}
		}
		payload, err := e.request(ctx, credential, http.MethodGet, "/documents", query, nil, false)
		if err != nil {
			return nil, err
		}
		documents, err := formstackArray(payload, "documents")
		if err != nil {
			return nil, err
		}
		return map[string]any{"documents": documents}, nil
	case "formstack_documents.get_document":
		document, err := e.document(ctx, credential, req.Input, "get document")
		return map[string]any{"document": document}, err
	case "formstack_documents.get_document_fields":
		documentID, err := providers.ProviderInputString(req.Input, "document_id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if attributes, ok := req.Input["attributes"].(bool); ok && attributes {
			query.Set("attributes", "1")
		}
		payload, err := e.request(ctx, credential, http.MethodGet, "/documents/"+url.PathEscape(documentID)+"/fields", query, nil, false)
		if err != nil {
			return nil, err
		}
		fields, err := formstackArray(payload, "fields")
		if err != nil {
			return nil, err
		}
		return map[string]any{"fields": fields}, nil
	case "formstack_documents.create_document":
		if err := formstackValidateCreate(req.Input); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodPost, "/documents", nil, formstackCopy(req.Input, nil), false)
		if err != nil {
			return nil, err
		}
		document, err := formstackObject(payload, "document")
		return map[string]any{"document": document}, err
	case "formstack_documents.update_document":
		documentID, err := providers.ProviderInputString(req.Input, "document_id")
		if err != nil {
			return nil, err
		}
		if err := formstackValidateUpdate(req.Input); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodPut, "/documents/"+url.PathEscape(documentID), nil, formstackCopy(req.Input, map[string]bool{"document_id": true}), false)
		if err != nil {
			return nil, err
		}
		document, err := formstackObject(payload, "document")
		return map[string]any{"document": document}, err
	case "formstack_documents.copy_document":
		documentID, err := providers.ProviderInputString(req.Input, "document_id")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if name := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "name")); name != "" {
			body["name"] = name
		}
		payload, err := e.request(ctx, credential, http.MethodPost, "/documents/"+url.PathEscape(documentID)+"/copy", nil, body, false)
		if err != nil {
			return nil, err
		}
		document, err := formstackObject(payload, "document")
		return map[string]any{"document": document}, err
	case "formstack_documents.delete_document":
		documentID, err := providers.ProviderInputString(req.Input, "document_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodDelete, "/documents/"+url.PathEscape(documentID), nil, nil, false)
		if err != nil {
			return nil, err
		}
		record, err := formstackObject(payload, "delete document")
		if err != nil {
			return nil, err
		}
		return map[string]any{"deleted": formstackSuccess(record["success"])}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity lists documents with a sentinel search term to prove the
// credential works. Formstack Documents exposes no account identity there.
func (e *formstackDocumentsExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readFormstackDocumentsCredential(credential)
	if err != nil {
		return "", err
	}
	query := url.Values{"search": {"__oomol_connector_validation__"}}
	payload, err := e.request(ctx, parsed, http.MethodGet, "/documents", query, nil, true)
	if err != nil {
		return "", err
	}
	if _, err := formstackArray(payload, "credential validation"); err != nil {
		return "", err
	}

	return "", nil
}

func readFormstackDocumentsCredential(credentials string) (formstackDocumentsCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return formstackDocumentsCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Formstack Documents Connection credential is required.")
	}
	var credential formstackDocumentsCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return formstackDocumentsCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Formstack Documents Connection credential must be a JSON object.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	if credential.APIKey == "" || credential.APISecret == "" {
		return formstackDocumentsCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Formstack Documents Connection credential needs apiKey and apiSecret.")
	}

	return credential, nil
}

func (e *formstackDocumentsExecutor) request(ctx context.Context, credential formstackDocumentsCredential, method, path string, query url.Values, body map[string]any, validate bool) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.APIKey+":"+credential.APISecret))},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := formstackErrorMessage(raw)
		if message == "" {
			message = fmt.Sprintf("Formstack Documents request failed with HTTP %d.", status)
		}
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Formstack Documents returned invalid JSON.")
	}

	return payload, nil
}

func formstackErrorMessage(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return text
	}
	if message, ok := payload.(string); ok {
		return strings.TrimSpace(message)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}

	return ""
}

func formstackValidateCreate(input map[string]any) error {
	documentType := strings.TrimSpace(providers.ProviderOptionalString(input, "type"))
	_, hasHTML := input["html"]
	_, hasFileURL := input["file_url"]
	if documentType == "html" {
		if _, ok := input["html"].(string); !ok {
			return contract.Errorf(contract.ErrInvalidInput, "html is required when type is html.")
		}
		if hasFileURL {
			return contract.Errorf(contract.ErrInvalidInput, "file_url cannot be used when type is html.")
		}
		return nil
	}
	if _, ok := input["file_url"].(string); !ok {
		return contract.Errorf(contract.ErrInvalidInput, "file_url is required for non-HTML document types.")
	}
	if hasHTML {
		return contract.Errorf(contract.ErrInvalidInput, "html can only be used when type is html.")
	}

	return nil
}

func formstackValidateUpdate(input map[string]any) error {
	for key := range input {
		if key != "document_id" {
			return nil
		}
	}

	return contract.Errorf(contract.ErrInvalidInput, "At least one document field must be provided.")
}

func formstackArray(payload any, name string) ([]any, error) {
	array, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Formstack Documents %s response must be an array.", name)
	}

	return array, nil
}

func formstackObject(payload any, name string) (map[string]any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Formstack Documents %s response must be an object.", name)
	}

	return object, nil
}

func formstackCopy(input map[string]any, skip map[string]bool) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if skip[key] {
			continue
		}
		out[key] = value
	}

	return out
}

func formstackSuccess(value any) bool {
	switch typed := value.(type) {
	case float64:
		return typed == 1
	case string:
		return typed == "1"
	case bool:
		return typed
	default:
		return false
	}
}

func (e *formstackDocumentsExecutor) document(ctx context.Context, credential formstackDocumentsCredential, input map[string]any, operation string) (map[string]any, error) {
	documentID, err := providers.ProviderInputString(input, "document_id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, credential, http.MethodGet, "/documents/"+url.PathEscape(documentID), nil, nil, false)
	if err != nil {
		return nil, err
	}

	return formstackObject(payload, operation)
}

// formstackDocumentsProxy forwards caller requests to the Formstack Documents
// API with HTTP Basic authentication, reusing the bounded generic proxy.
type formstackDocumentsProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewFormstackDocumentsProxy() *formstackDocumentsProxy {
	return &formstackDocumentsProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Basic " + apiKey
		},
	}}
}

func (p *formstackDocumentsProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readFormstackDocumentsCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": formstackDocumentsAPIBaseURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(credential.APIKey + ":" + credential.APISecret)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Formstack Documents Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
