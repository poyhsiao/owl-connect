package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var boldsignBaseURLByRegion = map[string]string{
	"us": "https://api.boldsign.com",
	"eu": "https://api-eu.boldsign.com",
	"ca": "https://api-ca.boldsign.com",
	"au": "https://api-au.boldsign.com",
}

const boldsignCreditsPath = "/v1/plan/apiCreditsCount"

// boldsignExecutor implements BoldSign's document, template and signing
// actions. The API key is region-scoped, so the region from the Connection
// credential picks the API host.
type boldsignExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBoldSignExecutor() *boldsignExecutor {
	return &boldsignExecutor{client: http.DefaultClient}
}

func (e *boldsignExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BoldSign", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}
	region, err := boldsignCredentialRegion(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := e.apiBaseURL(region)

	switch req.ActionID {
	case "boldsign.get_api_credits":
		payload, err := e.request(ctx, auth, secret, baseURL, http.MethodGet, boldsignCreditsPath, nil, nil, false)
		if err != nil {
			return nil, err
		}
		return boldsignCredits(payload)
	case "boldsign.list_documents":
		query := url.Values{}
		boldsignSetIntDefault(query, req.Input, "page", "Page", 1)
		if err := boldsignSetInt(query, req.Input, "pageSize", "PageSize"); err != nil {
			return nil, err
		}
		if err := boldsignSetStringArray(query, req.Input, "sentBy", "SentBy"); err != nil {
			return nil, err
		}
		if err := boldsignSetStringArray(query, req.Input, "recipients", "Recipients"); err != nil {
			return nil, err
		}
		for _, field := range [][2]string{
			{"transmitType", "TransmitType"},
			{"dateFilterType", "DateFilterType"},
			{"startDate", "StartDate"},
			{"endDate", "EndDate"},
			{"searchKey", "SearchKey"},
		} {
			boldsignSetString(query, req.Input, field[0], field[1])
		}
		if err := boldsignSetStringArray(query, req.Input, "statuses", "Status"); err != nil {
			return nil, err
		}
		if err := boldsignSetStringArray(query, req.Input, "labels", "Labels"); err != nil {
			return nil, err
		}
		if err := boldsignSetInt(query, req.Input, "nextCursor", "NextCursor"); err != nil {
			return nil, err
		}
		if err := boldsignSetStringArray(query, req.Input, "brandIds", "BrandIds"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, baseURL, http.MethodGet, "/v1/document/list", query, nil, false)
		if err != nil {
			return nil, err
		}
		return boldsignDocumentList(payload)
	case "boldsign.get_document_details":
		documentID, err := providers.ProviderInputString(req.Input, "documentId")
		if err != nil {
			return nil, err
		}
		query := url.Values{"documentId": {documentID}}
		payload, err := e.request(ctx, auth, secret, baseURL, http.MethodGet, "/v1/document/properties", query, nil, false)
		if err != nil {
			return nil, err
		}
		document, err := boldsignDocumentDetails(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"document": document}, nil
	case "boldsign.list_templates":
		query := url.Values{}
		boldsignSetIntDefault(query, req.Input, "page", "Page", 1)
		if err := boldsignSetInt(query, req.Input, "pageSize", "PageSize"); err != nil {
			return nil, err
		}
		for _, field := range [][2]string{
			{"templateType", "TemplateType"},
			{"searchKey", "SearchKey"},
			{"startDate", "StartDate"},
			{"endDate", "EndDate"},
		} {
			boldsignSetString(query, req.Input, field[0], field[1])
		}
		for _, field := range [][2]string{
			{"onBehalfOf", "OnBehalfOf"},
			{"createdBy", "CreatedBy"},
			{"labels", "TemplateLabels"},
			{"brandIds", "BrandIds"},
			{"sharedWithTeamIds", "SharedWithTeamId"},
		} {
			if err := boldsignSetStringArray(query, req.Input, field[0], field[1]); err != nil {
				return nil, err
			}
		}
		payload, err := e.request(ctx, auth, secret, baseURL, http.MethodGet, "/v1/template/list", query, nil, false)
		if err != nil {
			return nil, err
		}
		return boldsignTemplateList(payload)
	case "boldsign.get_template_details":
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		query := url.Values{"templateId": {templateID}}
		payload, err := e.request(ctx, auth, secret, baseURL, http.MethodGet, "/v1/template/properties", query, nil, false)
		if err != nil {
			return nil, err
		}
		template, err := boldsignTemplateDetails(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"template": template}, nil
	case "boldsign.send_document_from_template":
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		body, err := boldsignSendBody(req.Input)
		if err != nil {
			return nil, err
		}
		query := url.Values{"templateId": {templateID}}
		payload, err := e.request(ctx, auth, secret, baseURL, http.MethodPost, "/v1/template/send", query, body, false)
		if err != nil {
			return nil, err
		}
		response, err := boldsignResponseObject(payload, "BoldSign send-from-template response")
		if err != nil {
			return nil, err
		}
		documentID, err := boldsignRequiredString(response["documentId"], "documentId", "BoldSign send-from-template response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"documentId": documentID}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the API credits to prove the key and region pair.
func (e *boldsignExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "BoldSign", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return "", err
	}
	region, err := boldsignCredentialRegion(credential)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth, secret, e.apiBaseURL(region), http.MethodGet, boldsignCreditsPath, nil, nil, true)
	if err != nil {
		return "", err
	}
	if _, err := boldsignCredits(payload); err != nil {
		return "", err
	}

	return "boldsign:" + region, nil
}

func (e *boldsignExecutor) apiBaseURL(region string) string {
	if e.baseURL != "" {
		return e.baseURL
	}

	return boldsignBaseURLByRegion[region]
}

func (e *boldsignExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, baseURL, method, path string,
	query url.Values,
	body map[string]any,
	validate bool,
) (any, error) {
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := boldsignPayload(raw)
	if status < 200 || status >= 300 {
		return nil, boldsignStatusError(status, payload, validate)
	}

	return payload, nil
}

func boldsignPayload(raw []byte) any {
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

func boldsignCredentialRegion(credentials string) (string, error) {
	var raw struct {
		Region string `json:"region"`
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The BoldSign Connection credential must be JSON with an apiKey.")
	}

	return boldsignNormalizeRegion(raw.Region)
}

func boldsignNormalizeRegion(value string) (string, error) {
	region := strings.ToLower(strings.TrimSpace(value))
	switch region {
	case "us", "eu", "ca", "au":
		return region, nil
	default:
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The BoldSign Connection region must be one of us, eu, ca, or au.")
	}
}

func boldsignStatusError(status int, payload any, validate bool) error {
	message := boldsignErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("BoldSign request failed with status %d", status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(status, message)
	}
	if validate && status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status >= 400 && status < 500 && status != http.StatusUnauthorized && status != http.StatusForbidden {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func boldsignErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	response, _ := payload.(map[string]any)
	for _, key := range []string{"error", "message"} {
		if message, ok := response[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}

func boldsignCredits(payload any) (map[string]any, error) {
	response, err := boldsignResponseObject(payload, "BoldSign API credits response")
	if err != nil {
		return nil, err
	}
	credits, ok := response["BalanceCredits"].(float64)
	if !ok || math.IsNaN(credits) || math.IsInf(credits, 0) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BoldSign API credits response did not include BalanceCredits")
	}

	return map[string]any{"balanceCredits": credits}, nil
}

func boldsignDocumentList(payload any) (map[string]any, error) {
	response, err := boldsignResponseObject(payload, "BoldSign document list response")
	if err != nil {
		return nil, err
	}
	items, err := boldsignResultArray(response, "BoldSign document list response")
	if err != nil {
		return nil, err
	}
	documents := make([]any, 0, len(items))
	for _, item := range items {
		summary, err := boldsignDocumentSummary(item)
		if err != nil {
			return nil, err
		}
		documents = append(documents, summary)
	}
	pagination, err := boldsignPagination(response["pageDetails"], "BoldSign document list response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"documents": documents, "pagination": pagination}, nil
}

func boldsignDocumentSummary(value map[string]any) (map[string]any, error) {
	documentID, err := boldsignRequiredString(value["documentId"], "documentId", "BoldSign document list item")
	if err != nil {
		return nil, err
	}
	status, err := boldsignRequiredString(value["status"], "status", "BoldSign document list item")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"documentId": documentID,
		"title":      boldsignOptionalStringOrNil(value["messageTitle"]),
		"status":     status,
		"createdAt":  boldsignNullableInteger(value["createdDate"]),
		"activityAt": boldsignNullableInteger(value["activityDate"]),
		"expiryAt":   boldsignNullableInteger(value["expiryDate"]),
		"labels":     boldsignStringArray(value["labels"]),
		"cursor":     boldsignNullableInteger(value["cursor"]),
		"raw":        value,
	}, nil
}

func boldsignDocumentDetails(payload any) (map[string]any, error) {
	response, err := boldsignResponseObject(payload, "BoldSign document details response")
	if err != nil {
		return nil, err
	}
	documentID, err := boldsignRequiredString(response["documentId"], "documentId", "BoldSign document details response")
	if err != nil {
		return nil, err
	}
	status, err := boldsignRequiredString(response["status"], "status", "BoldSign document details response")
	if err != nil {
		return nil, err
	}
	signers, err := boldsignObjectArray(response["signerDetails"], "signerDetails", "BoldSign document details response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"documentId":  documentID,
		"title":       boldsignOptionalStringOrNil(response["messageTitle"]),
		"description": boldsignOptionalStringOrNil(response["documentDescription"]),
		"status":      status,
		"createdAt":   boldsignNullableInteger(response["createdDate"]),
		"expiryAt":    boldsignNullableInteger(response["expiryDate"]),
		"labels":      boldsignStringArray(response["labels"]),
		"signers":     signers,
		"raw":         response,
	}, nil
}

func boldsignTemplateList(payload any) (map[string]any, error) {
	response, err := boldsignResponseObject(payload, "BoldSign template list response")
	if err != nil {
		return nil, err
	}
	items, err := boldsignResultArray(response, "BoldSign template list response")
	if err != nil {
		return nil, err
	}
	templates := make([]any, 0, len(items))
	for _, item := range items {
		templateID, err := boldsignRequiredString(item["documentId"], "documentId", "BoldSign template list item")
		if err != nil {
			return nil, err
		}
		templates = append(templates, map[string]any{
			"templateId":  templateID,
			"name":        boldsignOptionalStringOrNil(item["templateName"]),
			"description": boldsignOptionalStringOrNil(item["templateDescription"]),
			"createdAt":   boldsignNullableInteger(item["createdDate"]),
			"activityAt":  boldsignNullableInteger(item["activityDate"]),
			"labels":      boldsignStringArray(item["templateLabels"]),
			"accessType":  boldsignOptionalStringOrNil(item["accessType"]),
			"raw":         item,
		})
	}
	pagination, err := boldsignPagination(response["pageDetails"], "BoldSign template list response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"templates": templates, "pagination": pagination}, nil
}

func boldsignTemplateDetails(payload any) (map[string]any, error) {
	response, err := boldsignResponseObject(payload, "BoldSign template details response")
	if err != nil {
		return nil, err
	}
	templateID, err := boldsignRequiredString(response["templateId"], "templateId", "BoldSign template details response")
	if err != nil {
		return nil, err
	}
	roles, err := boldsignObjectArray(response["roles"], "roles", "BoldSign template details response")
	if err != nil {
		return nil, err
	}
	files, err := boldsignObjectArray(response["files"], "files", "BoldSign template details response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"templateId":      templateID,
		"title":           boldsignOptionalStringOrNil(response["title"]),
		"description":     boldsignOptionalStringOrNil(response["description"]),
		"documentTitle":   boldsignOptionalStringOrNil(response["documentTitle"]),
		"documentMessage": boldsignOptionalStringOrNil(response["documentMessage"]),
		"createdAt":       boldsignNullableInteger(response["createdDate"]),
		"labels":          boldsignStringArray(response["templateLabels"]),
		"roles":           roles,
		"files":           files,
		"raw":             response,
	}, nil
}

func boldsignPagination(value any, context string) (map[string]any, error) {
	pageDetails, err := boldsignResponseObject(value, context+" pageDetails")
	if err != nil {
		return nil, err
	}
	page, err := boldsignNullableResponseInteger(pageDetails["page"], "page", context)
	if err != nil {
		return nil, err
	}
	pageSize, err := boldsignNullableResponseInteger(pageDetails["pageSize"], "pageSize", context)
	if err != nil {
		return nil, err
	}
	totalRecords, err := boldsignNullableResponseInteger(pageDetails["totalRecordsCount"], "totalRecordsCount", context)
	if err != nil {
		return nil, err
	}
	totalPages, err := boldsignNullableResponseInteger(pageDetails["totalPages"], "totalPages", context)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"page":         page,
		"pageSize":     pageSize,
		"totalRecords": totalRecords,
		"totalPages":   totalPages,
	}, nil
}

func boldsignResponseObject(value any, context string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not an object", context)
	}

	return object, nil
}

func boldsignRequiredString(value any, fieldName, context string) (string, error) {
	text, _ := value.(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s did not include %s", context, fieldName)
	}

	return text, nil
}

func boldsignResultArray(response map[string]any, context string) ([]map[string]any, error) {
	value, ok := response["result"]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s did not include result", context)
	}

	return boldsignObjectArray(value, "result", context)
}

func boldsignObjectArray(value any, fieldName, context string) ([]map[string]any, error) {
	if value == nil {
		return []map[string]any{}, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s %s was not an array", context, fieldName)
	}
	objects := make([]map[string]any, 0, len(items))
	for index, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s %s[%d] was not an object", context, fieldName, index)
		}
		objects = append(objects, object)
	}

	return objects, nil
}

func boldsignStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func boldsignNullableInteger(value any) any {
	if value == nil {
		return nil
	}
	if number, ok := value.(float64); ok && number == math.Trunc(number) {
		return number
	}

	return nil
}

func boldsignNullableResponseInteger(value any, fieldName, context string) (any, error) {
	if value == nil {
		return nil, nil
	}
	number, ok := value.(float64)
	if !ok || number != math.Trunc(number) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s %s was not an integer", context, fieldName)
	}

	return number, nil
}

func boldsignOptionalStringOrNil(value any) any {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	return text
}

func boldsignSetString(query url.Values, input map[string]any, inputName, queryName string) {
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, inputName)); value != "" {
		query.Set(queryName, value)
	}
}

func boldsignSetInt(query url.Values, input map[string]any, inputName, queryName string) error {
	value, ok, err := providers.ProviderOptionalInt(input, inputName)
	if err != nil {
		return err
	}
	if ok {
		query.Set(queryName, strconv.Itoa(value))
	}

	return nil
}

func boldsignSetIntDefault(query url.Values, input map[string]any, inputName, queryName string, fallback int) {
	value, ok, err := providers.ProviderOptionalInt(input, inputName)
	if err != nil || !ok {
		value = fallback
	}
	query.Set(queryName, strconv.Itoa(value))
}

func boldsignSetStringArray(query url.Values, input map[string]any, inputName, queryName string) error {
	items, ok, err := boldsignInputStringArray(input, inputName)
	if err != nil || !ok {
		return err
	}
	for _, item := range items {
		query.Add(queryName, item.(string))
	}

	return nil
}

func boldsignInputStringArray(input map[string]any, name string) ([]any, bool, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return nil, false, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must contain strings.", name)
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must contain strings.", name)
		}
		out = append(out, text)
	}

	return out, true, nil
}

func boldsignSendBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	for _, name := range []string{"title", "message", "expiryDateType", "onBehalfOf"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
			body[name] = value
		}
	}
	if value, ok := input["roles"]; ok && value != nil {
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "roles must be an array.")
		}
		roles := make([]any, 0, len(items))
		for _, item := range items {
			role, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "roles must contain objects.")
			}
			entry := map[string]any{}
			for _, name := range []string{"roleIndex", "signerOrder"} {
				if number, ok, err := providers.ProviderOptionalInt(role, name); err != nil {
					return nil, err
				} else if ok {
					entry[name] = number
				}
			}
			for _, name := range []string{"signerName", "signerEmail", "privateMessage", "signerType", "locale"} {
				if text := strings.TrimSpace(providers.ProviderOptionalString(role, name)); text != "" {
					entry[name] = text
				}
			}
			roles = append(roles, entry)
		}
		body["roles"] = roles
	}
	for _, field := range [][2]string{{"fileUrls", "fileUrls"}, {"labels", "labels"}} {
		if items, ok, err := boldsignInputStringArray(input, field[0]); err != nil {
			return nil, err
		} else if ok {
			if field[0] == "fileUrls" {
				for _, item := range items {
					if err := boldsignValidateFileURL(item.(string)); err != nil {
						return nil, err
					}
				}
			}
			body[field[1]] = items
		}
	}
	if items, ok, err := boldsignInputStringArray(input, "cc"); err != nil {
		return nil, err
	} else if ok {
		cc := make([]any, 0, len(items))
		for _, item := range items {
			cc = append(cc, map[string]any{"emailAddress": item})
		}
		body["cc"] = cc
	}
	for _, field := range [][2]string{
		{"disableEmails", "disableEmails"},
		{"disableSms", "disableSMS"},
		{"enableSigningOrder", "enableSigningOrder"},
		{"enableReassign", "enableReassign"},
		{"enablePrintAndSign", "enablePrintAndSign"},
		{"isSandbox", "isSandbox"},
	} {
		if value, ok := input[field[0]].(bool); ok {
			body[field[1]] = value
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "expiryValue"); err != nil {
		return nil, err
	} else if ok {
		body["expiryValue"] = value
	}
	if metadata, ok := input["metadata"].(map[string]any); ok {
		body["metaData"] = metadata
	}

	return body, nil
}

// boldsignValidateFileURL rejects non-public URLs that BoldSign would fetch
// server-side from fileUrls.
func boldsignValidateFileURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || !parsed.IsAbs() {
		return contract.Errorf(contract.ErrInvalidInput, "fileUrls must contain absolute https URLs.")
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "fileUrls must target a public host.")
	}

	return nil
}

type boldsignProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBoldSignProxy() *boldsignProxy {
	return &boldsignProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "X-API-KEY", apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *boldsignProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BoldSign")
	if err != nil {
		return nil, err
	}
	region, err := boldsignCredentialRegion(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": boldsignBaseURLByRegion[region], "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BoldSign Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
