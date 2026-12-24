package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const affindaDefaultAPIBaseURL = "https://api.affinda.com"

var affindaOfficialAPIBaseURLs = map[string]bool{
	"https://api.affinda.com":     true,
	"https://api.us1.affinda.com": true,
	"https://api.eu1.affinda.com": true,
}

const (
	affindaOrganizationsPath = "/v3/organizations"
	affindaWorkspacesPath    = "/v3/workspaces"
	affindaDocumentTypesPath = "/v3/document_types"
	affindaDocumentsPath     = "/v3/documents"
)

// affindaExecutor implements the Affinda organization, workspace, document type and document actions.
type affindaExecutor struct {
	client *http.Client
	// baseURL overrides the credential API base URL; tests set it.
	baseURL string
}

func NewAffindaExecutor() *affindaExecutor {
	return &affindaExecutor{client: http.DefaultClient}
}

func (e *affindaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Affinda", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL, err := affindaBaseURL(req.Credentials)
	if err != nil {
		return nil, err
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	switch req.ActionID {
	case "affinda.list_organizations":
		payload, err := e.call(ctx, auth, secret, baseURL, affindaRequest{Method: http.MethodGet, Path: affindaOrganizationsPath})
		if err != nil {
			return nil, err
		}
		organizations, err := affindaArray(payload, "organizations")
		if err != nil {
			return nil, err
		}
		return map[string]any{"organizations": organizations}, nil
	case "affinda.list_workspaces":
		query := url.Values{}
		affindaSetQuery(query, "organization", affindaOptionalString(req.Input["organization"]))
		affindaSetQuery(query, "name", affindaOptionalString(req.Input["name"]))
		payload, err := e.call(ctx, auth, secret, baseURL, affindaRequest{Method: http.MethodGet, Path: affindaWorkspacesPath, Query: query})
		if err != nil {
			return nil, err
		}
		workspaces, err := affindaArray(payload, "workspaces")
		if err != nil {
			return nil, err
		}
		return map[string]any{"workspaces": workspaces}, nil
	case "affinda.list_document_types":
		query := url.Values{}
		affindaSetQuery(query, "organization", affindaOptionalString(req.Input["organization"]))
		affindaSetQuery(query, "workspace", affindaOptionalString(req.Input["workspace"]))
		payload, err := e.call(ctx, auth, secret, baseURL, affindaRequest{Method: http.MethodGet, Path: affindaDocumentTypesPath, Query: query})
		if err != nil {
			return nil, err
		}
		documentTypes, err := affindaArray(payload, "document types")
		if err != nil {
			return nil, err
		}
		return map[string]any{"documentTypes": documentTypes}, nil
	case "affinda.create_document_from_url":
		wait, _ := req.Input["wait"].(bool)
		if deleteAfterParse, ok := req.Input["deleteAfterParse"].(bool); ok && deleteAfterParse && !wait {
			return nil, contract.Errorf(contract.ErrInvalidInput, "deleteAfterParse is only compatible with wait true.")
		}
		payload, err := e.call(ctx, auth, secret, baseURL, affindaRequest{
			Method:    http.MethodPost,
			Path:      affindaDocumentsPath,
			Multipart: affindaDocumentForm(req.Input),
		})
		if err != nil {
			return nil, err
		}
		document, err := affindaObject(payload, "document")
		if err != nil {
			return nil, err
		}
		return map[string]any{"document": document}, nil
	case "affinda.list_documents":
		payload, err := e.call(ctx, auth, secret, baseURL, affindaRequest{Method: http.MethodGet, Path: affindaDocumentsPath, Query: affindaListDocumentsQuery(req.Input)})
		if err != nil {
			return nil, err
		}
		page, err := affindaObject(payload, "document page")
		if err != nil {
			return nil, err
		}
		documents, err := affindaArray(page["results"], "documents")
		if err != nil {
			return nil, err
		}
		count, ok := page["count"].(float64)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Affinda document page is missing count.")
		}
		return map[string]any{
			"documents": documents,
			"count":     count,
			"next":      affindaNullableString(page["next"]),
			"previous":  affindaNullableString(page["previous"]),
		}, nil
	case "affinda.get_document":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		affindaSetQuery(query, "compact", affindaOptionalBool(req.Input["compact"]))
		payload, err := e.call(ctx, auth, secret, baseURL, affindaRequest{
			Method: http.MethodGet,
			Path:   affindaDocumentsPath + "/" + providers.JSEncode(identifier),
			Query:  query,
		})
		if err != nil {
			return nil, err
		}
		document, err := affindaObject(payload, "document")
		if err != nil {
			return nil, err
		}
		return map[string]any{"document": document}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

type affindaRequest struct {
	Method    string
	Path      string
	Query     url.Values
	Body      any
	Multipart *providers.MultipartBody
}

func (e *affindaExecutor) call(ctx context.Context, auth providers.APIKeyAuth, secret, baseURL string, request affindaRequest) (any, error) {
	target := strings.TrimRight(baseURL, "/") + request.Path
	if encoded := request.Query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{
		Method:  request.Method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}
	switch {
	case request.Multipart != nil:
		call.Multipart = request.Multipart
	case request.Body != nil:
		call.Body = request.Body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := affindaPayload(raw)
	if parseErr != nil {
		return nil, parseErr
	}
	if status < 200 || status >= 300 {
		message := affindaErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "Affinda request failed"
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}

	return payload, nil
}

func affindaPayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Affinda returned invalid JSON.")
	}

	return payload, nil
}

func affindaErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, field := range []string{"detail", "message"} {
				if message, ok := first[field].(string); ok && message != "" {
					return message
				}
			}
		}
	}
	for _, field := range []string{"detail", "message", "error"} {
		if message, ok := record[field].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func affindaBaseURL(credentials string) (string, error) {
	var credential struct {
		APIBaseURL string `json:"apiBaseUrl"`
	}
	_ = json.Unmarshal([]byte(credentials), &credential)
	rawBaseURL := strings.TrimSpace(credential.APIBaseURL)
	if rawBaseURL == "" {
		return affindaDefaultAPIBaseURL, nil
	}

	parsed, err := url.Parse(rawBaseURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Affinda Connection apiBaseUrl must be an official Affinda API URL.")
	}
	origin := parsed.Scheme + "://" + parsed.Host
	if !affindaOfficialAPIBaseURLs[origin] {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Affinda Connection apiBaseUrl must be an official Affinda API URL.")
	}

	return origin, nil
}

func affindaDocumentForm(input map[string]any) *providers.MultipartBody {
	form := &providers.MultipartBody{}
	appendString := func(inputName, fieldName string) {
		if value, ok := input[inputName].(string); ok {
			form.Parts = append(form.Parts, providers.MultipartPart{Name: fieldName, Content: []byte(value)})
		}
	}
	appendBool := func(inputName, fieldName string) {
		if value, ok := input[inputName].(bool); ok {
			form.Parts = append(form.Parts, providers.MultipartPart{Name: fieldName, Content: []byte(strconv.FormatBool(value))})
		}
	}
	appendString("url", "url")
	appendString("workspace", "workspace")
	appendString("documentType", "document_type")
	appendBool("wait", "wait")
	appendString("customIdentifier", "custom_identifier")
	appendString("fileName", "file_name")
	appendString("expiryTime", "expiry_time")
	appendString("language", "language")
	appendBool("rejectDuplicates", "reject_duplicates")
	appendBool("lowPriority", "low_priority")
	appendBool("compact", "compact")
	appendBool("deleteAfterParse", "delete_after_parse")
	appendBool("enableValidationTool", "enable_validation_tool")
	appendBool("useOcr", "use_ocr")
	appendString("llmHint", "llm_hint")

	return form
}

func affindaListDocumentsQuery(input map[string]any) url.Values {
	query := url.Values{}
	affindaSetQuery(query, "offset", input["offset"])
	affindaSetQuery(query, "limit", input["limit"])
	for inputName, queryName := range map[string]string{
		"workspace": "workspace", "state": "state", "search": "search", "customIdentifier": "custom_identifier",
	} {
		affindaSetQuery(query, queryName, affindaOptionalString(input[inputName]))
	}
	affindaSetQuery(query, "tags", input["tags"])
	for inputName, queryName := range map[string]string{
		"includeData": "include_data", "failed": "failed", "ready": "ready", "validatable": "validatable", "compact": "compact",
	} {
		affindaSetQuery(query, queryName, affindaOptionalBool(input[inputName]))
	}

	return query
}

func affindaSetQuery(query url.Values, name string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case []any:
		for _, item := range typed {
			affindaSetQuery(query, name, item)
		}
	case string:
		if typed != "" {
			query.Add(name, typed)
		}
	case float64:
		query.Add(name, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Add(name, strconv.Itoa(typed))
	case bool:
		query.Add(name, strconv.FormatBool(typed))
	}
}

func affindaOptionalString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func affindaOptionalBool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func affindaArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Affinda %s response was not an array.", label)
	}

	return items, nil
}

func affindaObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Affinda %s response was not an object.", label)
	}

	return record, nil
}

func affindaNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}
