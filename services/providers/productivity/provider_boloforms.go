package productivity

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const boloformsBaseURL = "https://sapi.boloforms.com"

// boloformsExecutor implements BoloForms document, template and form actions.
type boloformsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBoloFormsExecutor() *boloformsExecutor {
	return &boloformsExecutor{client: http.DefaultClient, baseURL: boloformsBaseURL}
}

func (e *boloformsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BoloForms", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "boloforms.list_documents":
		query := url.Values{}
		for _, name := range []string{"query", "documentId", "filter", "sortBy", "sortOrder", "dateFrom", "dateTo"} {
			boloformsSetString(query, req.Input, name)
		}
		for _, name := range []string{"page", "limit"} {
			if err := boloformsSetInt(query, req.Input, name); err != nil {
				return nil, err
			}
		}
		headers := map[string]string{}
		if workspaceID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "workspaceId")); workspaceID != "" {
			headers["workspaceid"] = workspaceID
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/signature/get-documents", query, nil, headers, false)
		if err != nil {
			return nil, err
		}
		return boloformsListDocuments(payload)
	case "boloforms.send_template_for_signing":
		body, err := boloformsSendBody(req.Input)
		if err != nil {
			return nil, err
		}
		// This endpoint handles both PDF_TEMPLATE and FORM_TEMPLATE;
		// body.signingType selects the template type.
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/signature/pdf-template-lambda", nil, body, nil, false)
		if err != nil {
			return nil, err
		}
		return boloformsSendResult(payload)
	case "boloforms.list_template_respondents":
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		query := url.Values{"templateId": {templateID}}
		for _, name := range []string{"page", "limit"} {
			if err := boloformsSetInt(query, req.Input, name); err != nil {
				return nil, err
			}
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/signature/get-template-respondent", query, nil, nil, false)
		if err != nil {
			return nil, err
		}
		record := boloformsData(payload)
		respondentValue := record["respondents"]
		if respondentValue == nil {
			respondentValue = record["signers"]
		}
		rawRespondents, err := boloformsRecordArray(respondentValue)
		if err != nil {
			return nil, err
		}
		respondents := make([]any, 0, len(rawRespondents))
		for _, item := range rawRespondents {
			respondents = append(respondents, boloformsSignerSummary(item))
		}
		out := map[string]any{"respondents": respondents}
		boloformsSetOptionalString(out, "templateId", record["templateId"])
		boloformsSetOptionalInt(out, "page", record["page"])
		boloformsSetOptionalInt(out, "limit", record["limit"])
		boloformsSetOptionalInt(out, "total", boloformsFirstValue(record, "total", "totalCount"))
		return out, nil
	case "boloforms.get_form_responses":
		formID, err := providers.ProviderInputString(req.Input, "formId")
		if err != nil {
			return nil, err
		}
		query := url.Values{"formId": {formID}}
		for _, name := range []string{"page", "limit"} {
			if err := boloformsSetInt(query, req.Input, name); err != nil {
				return nil, err
			}
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/signature/get-form-responses", query, nil, nil, false)
		if err != nil {
			return nil, err
		}
		record := boloformsData(payload)
		rawResponses, err := boloformsRecordArray(record["responses"])
		if err != nil {
			return nil, err
		}
		responses := make([]any, 0, len(rawResponses))
		for _, item := range rawResponses {
			responses = append(responses, boloformsFormResponse(item))
		}
		out := map[string]any{"responses": responses}
		boloformsSetOptionalString(out, "formId", record["formId"])
		boloformsSetOptionalInt(out, "page", record["page"])
		boloformsSetOptionalInt(out, "limit", record["limit"])
		boloformsSetOptionalInt(out, "total", boloformsFirstValue(record, "total", "totalCount"))
		return out, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity probes the document list to prove the API key.
func (e *boloformsExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "BoloForms", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return "", err
	}
	query := url.Values{"page": {"1"}, "limit": {"1"}}
	if _, err := e.request(ctx, auth, secret, http.MethodGet, "/signature/get-documents", query, nil, nil, true); err != nil {
		return "", err
	}

	return "boloforms", nil
}

func (e *boloformsExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, method, path string,
	query url.Values,
	body map[string]any,
	headers map[string]string,
	validate bool,
) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	requestHeaders := map[string]string{"accept": "application/json"}
	if auth.HeaderName != "" {
		requestHeaders[auth.HeaderName] = auth.HeaderValue
	}
	for name, value := range headers {
		requestHeaders[name] = value
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: requestHeaders}
	if body != nil {
		call.Body = body
		requestHeaders["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := boloformsPayload(raw)
	if status < 200 || status >= 300 {
		return nil, boloformsStatusError(status, payload, validate)
	}

	return payload, nil
}

func boloformsPayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func boloformsStatusError(status int, payload any, validate bool) error {
	message := boloformsErrorMessage(payload)
	if message == "" {
		message = "BoloForms request failed with status " + strconv.Itoa(status)
	}
	if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func boloformsErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	data, _ := record["data"].(map[string]any)
	for _, candidate := range []map[string]any{record, data} {
		for _, key := range []string{"message", "error"} {
			if message, ok := candidate[key].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}

	return ""
}

func boloformsData(payload any) map[string]any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	topData, ok := record["data"].(map[string]any)
	if !ok {
		return record
	}
	if nested, ok := topData["data"].(map[string]any); ok {
		return nested
	}

	return topData
}

func boloformsListDocuments(payload any) (map[string]any, error) {
	record := boloformsData(payload)
	rawDocuments, err := boloformsRecordArray(record["documents"])
	if err != nil {
		return nil, err
	}
	documents := make([]any, 0, len(rawDocuments))
	for _, item := range rawDocuments {
		document := map[string]any{}
		for _, field := range []string{"documentId", "documentName", "signingType", "status", "createdAt", "updatedAt"} {
			value, err := boloformsRequiredString(item[field], field)
			if err != nil {
				return nil, err
			}
			document[field] = value
		}
		documents = append(documents, document)
	}
	out := map[string]any{"documents": documents}
	boloformsSetOptionalString(out, "message", record["message"])
	boloformsSetOptionalInt(out, "documentsCount", record["documentsCount"])
	boloformsSetOptionalInt(out, "formCount", record["formCount"])
	boloformsSetOptionalInt(out, "page", record["page"])
	boloformsSetOptionalInt(out, "limit", record["limit"])

	return out, nil
}

func boloformsSendBody(input map[string]any) (map[string]any, error) {
	documentID, err := providers.ProviderInputString(input, "documentId")
	if err != nil {
		return nil, err
	}
	signingType, err := providers.ProviderInputString(input, "signingType")
	if err != nil {
		return nil, err
	}
	signers := make([]any, 0)
	value, ok := input["signers"]
	if !ok || value == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "signers must be an array.")
	}
	if items, ok := value.([]any); ok {
		for _, item := range items {
			signer, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "signers must contain objects.")
			}
			name, err := providers.ProviderInputString(signer, "name")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "signers.name must be a non-empty string.")
			}
			email, err := providers.ProviderInputString(signer, "email")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "signers.email must be a non-empty string.")
			}
			entry := map[string]any{"name": name, "email": email}
			for _, field := range []string{"subject", "message", "roleTitle"} {
				if text := strings.TrimSpace(providers.ProviderOptionalString(signer, field)); text != "" {
					entry[field] = text
				}
			}
			if roleColor := strings.TrimSpace(providers.ProviderOptionalString(signer, "roleColor")); roleColor != "" {
				entry["roleColour"] = roleColor
			}
			signers = append(signers, entry)
		}
	} else {
		return nil, contract.Errorf(contract.ErrInvalidInput, "signers must be an array.")
	}
	body := map[string]any{"documentId": documentID, "signingType": signingType, "receiversList": signers}
	subject := strings.TrimSpace(providers.ProviderOptionalString(input, "mailSubject"))
	message := strings.TrimSpace(providers.ProviderOptionalString(input, "mailMessage"))
	if subject != "" || message != "" {
		mailData := map[string]any{}
		if subject != "" {
			mailData["subject"] = subject
		}
		if message != "" {
			mailData["message"] = message
		}
		body["mailData"] = mailData
	}
	if variables, ok := input["customVariables"].(map[string]any); ok {
		body["variablesData"] = variables
	}
	if pdfData, ok := input["pdfData"].(map[string]any); ok {
		body["pdfData"] = pdfData
	}

	return body, nil
}

func boloformsSendResult(payload any) (map[string]any, error) {
	record := boloformsData(payload)
	signerValue := record["signers"]
	if signerValue == nil {
		signerValue = record["respondents"]
	}
	rawSigners, err := boloformsRecordArray(signerValue)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"success": true}
	boloformsSetOptionalString(out, "message", record["message"])
	boloformsSetOptionalString(out, "documentId", record["documentId"])
	boloformsSetOptionalString(out, "documentName", record["documentName"])
	boloformsSetOptionalString(out, "signingType", record["signingType"])
	if len(rawSigners) > 0 {
		signers := make([]any, 0, len(rawSigners))
		for _, item := range rawSigners {
			signers = append(signers, boloformsSignerSummary(item))
		}
		out["signers"] = signers
	}
	known := map[string]bool{"message": true, "documentId": true, "documentName": true, "signingType": true, "signers": true}
	for key := range record {
		if !known[key] {
			out["raw"] = record
			break
		}
	}

	return out, nil
}

func boloformsSignerSummary(input map[string]any) map[string]any {
	roleColorValue := input["roleColor"]
	if roleColorValue == nil {
		roleColorValue = input["roleColour"]
	}
	out := map[string]any{}
	for _, field := range []string{"respondentDocumentId", "signerId", "name", "email", "status", "roleTitle"} {
		boloformsSetOptionalString(out, field, input[field])
	}
	boloformsSetOptionalString(out, "roleColor", roleColorValue)
	if value, ok := input["hasDeclined"].(bool); ok {
		out["hasDeclined"] = value
	}
	boloformsSetOptionalInt(out, "signingOrderNo", input["signingOrderNo"])
	if len(out) != len(input) {
		out["raw"] = input
	}

	return out
}

func boloformsFormResponse(input map[string]any) map[string]any {
	out := map[string]any{}
	for _, field := range []string{"responseId", "name", "email", "submittedAt"} {
		boloformsSetOptionalString(out, field, input[field])
	}
	answersValue := input["answers"]
	if answersValue == nil {
		answersValue = input["data"]
	}
	if answers, ok := answersValue.(map[string]any); ok {
		out["answers"] = answers
	}
	if len(out) != len(input) {
		out["raw"] = input
	}

	return out
}

func boloformsRecordArray(value any) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, nil
	}
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BoloForms array item was not an object.")
		}
		records = append(records, record)
	}

	return records, nil
}

func boloformsRequiredString(value any, fieldName string) (string, error) {
	text, _ := value.(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "BoloForms response missing string field: %s", fieldName)
	}

	return text, nil
}

func boloformsFirstValue(record map[string]any, names ...string) any {
	for _, name := range names {
		if value := record[name]; value != nil {
			return value
		}
	}

	return nil
}

func boloformsSetOptionalString(out map[string]any, name string, value any) {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		out[name] = strings.TrimSpace(text)
	}
}

func boloformsSetOptionalInt(out map[string]any, name string, value any) {
	switch number := value.(type) {
	case int:
		out[name] = number
	case float64:
		if number == math.Trunc(number) {
			out[name] = int(number)
		}
	}
}

func boloformsSetInt(query url.Values, input map[string]any, name string) error {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func boloformsSetString(query url.Values, input map[string]any, name string) {
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
		query.Set(name, value)
	}
}

type boloformsProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBoloFormsProxy() *boloformsProxy {
	return &boloformsProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "x-api-key", apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *boloformsProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BoloForms")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": boloformsBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BoloForms Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
