package marketing

import (
	"context"
	"encoding/base64"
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

const onePageCrmAPIBaseURL = "https://app.onepagecrm.com/api/v3"

type onePageCrmCredential struct {
	UserID string `json:"userId"`
	APIKey string `json:"apiKey"`
}

// onePageCrmExecutor implements the OnePageCRM contact and deal actions, the
// /users identity query, and the OnePageCRM proxy.
type onePageCrmExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOnePageCrmExecutor() *onePageCrmExecutor {
	return &onePageCrmExecutor{client: http.DefaultClient, baseURL: onePageCrmAPIBaseURL}
}

func (e *onePageCrmExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any
	outputKey := ""
	list := false
	switch req.ActionID {
	case "one_page_crm.list_contacts":
		path = "/contacts"
		onePageCrmContactsQuery(query, req.Input)
		outputKey, list = "contacts", true
	case "one_page_crm.get_contact":
		id, err := onePageCrmRequiredID(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/contacts/"+id, "contact"
	case "one_page_crm.create_contact":
		method, path, outputKey = http.MethodPost, "/contacts", "contact"
		body = onePageCrmCompact(req.Input, [][2]string{
			{"title", "title"},
			{"firstName", "first_name"},
			{"lastName", "last_name"},
			{"jobTitle", "job_title"},
			{"starred", "starred"},
			{"companyId", "company_id"},
			{"companyName", "company_name"},
			{"urls", "urls"},
			{"phones", "phones"},
			{"emails", "emails"},
			{"statusId", "status_id"},
			{"tags", "tags"},
			{"leadSourceId", "lead_source_id"},
			{"background", "background"},
			{"ownerId", "owner_id"},
		})
	case "one_page_crm.list_deals":
		path = "/deals"
		onePageCrmDealsQuery(query, req.Input)
		outputKey, list = "deals", true
	case "one_page_crm.get_deal":
		id, err := onePageCrmRequiredID(req.Input, "dealId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/deals/"+id, "deal"
	case "one_page_crm.create_deal":
		method, path, outputKey = http.MethodPost, "/deals", "deal"
		body = onePageCrmCompact(req.Input, [][2]string{
			{"contactId", "contact_id"},
			{"ownerId", "owner_id"},
			{"pipelineId", "pipeline_id"},
			{"salesPipelineId", "sales_pipeline_id"},
			{"name", "name"},
			{"text", "text"},
			{"stage", "stage"},
			{"status", "status"},
			{"expectedCloseDate", "expected_close_date"},
			{"closeDate", "close_date"},
			{"date", "date"},
			{"amount", "amount"},
			{"months", "months"},
			{"cost", "cost"},
			{"commissionBase", "commission_base"},
			{"commissionType", "commission_type"},
			{"commission", "commission"},
			{"commissionPercentage", "commission_percentage"},
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, _, err := e.call(ctx, credential, method, path, query, body)
	if err != nil {
		return nil, err
	}
	if list {
		return onePageCrmListResult(raw, outputKey)
	}

	return onePageCrmRecordResult(raw, outputKey)
}

// QueryIdentity reads the authenticated users to prove the credential works.
// OnePageCRM identifies the account by the configured user id.
func (e *onePageCrmExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := e.readCredential(credential)
	if err != nil {
		return "", err
	}
	raw, status, err := e.call(ctx, parsed, http.MethodGet, "/users", nil, nil)
	if err != nil {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "OnePageCRM rejected the credential.")
		}

		return "", err
	}
	payload, err := providers.ProviderJSONObject(raw, "OnePageCRM user")
	if err != nil {
		return "", err
	}
	data, err := onePageCrmObject(payload["data"], "data")
	if err != nil {
		return "", err
	}
	if users, ok := data["users"].([]any); ok {
		for _, item := range users {
			wrapper, _ := item.(map[string]any)
			user, _ := wrapper["user"].(map[string]any)
			if user == nil {
				user = wrapper
			}
			if id, _ := user["id"].(string); strings.TrimSpace(id) == parsed.UserID {
				return "one_page_crm:" + parsed.UserID, nil
			}
		}
	}

	return "one_page_crm:" + parsed.UserID, nil
}

func (e *onePageCrmExecutor) call(ctx context.Context, credential onePageCrmCredential, method, path string, query url.Values, body map[string]any) ([]byte, int, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	var payload any
	if body != nil {
		payload = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    payload,
		Headers: map[string]string{"authorization": onePageCrmAuthorization(credential)},
	})
	if err != nil {
		return nil, 0, err
	}
	if status < 200 || status >= 300 {
		return raw, status, onePageCrmStatusError(raw, status)
	}

	return raw, status, nil
}

func (e *onePageCrmExecutor) readCredential(credentials string) (onePageCrmCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return onePageCrmCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The OnePageCRM Connection credential is required.")
	}
	var credential onePageCrmCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return onePageCrmCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The OnePageCRM Connection credential must be a JSON object.")
	}
	credential.UserID = strings.TrimSpace(credential.UserID)
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.UserID == "" || credential.APIKey == "" {
		return onePageCrmCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The OnePageCRM Connection credential needs userId and apiKey.")
	}

	return credential, nil
}

func onePageCrmAuthorization(credential onePageCrmCredential) string {
	raw := credential.UserID + ":" + credential.APIKey

	return "Basic " + base64.StdEncoding.EncodeToString([]byte(raw))
}

func onePageCrmRequiredID(input map[string]any, name string) (string, error) {
	value, _ := input[name].(string)
	value = strings.TrimSpace(value)
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return url.PathEscape(value), nil
}

func onePageCrmContactsQuery(query url.Values, input map[string]any) {
	for _, field := range [][2]string{
		{"search", "search"},
		{"ownerId", "owner_id"},
		{"tag", "tag"},
		{"filterId", "filter_id"},
		{"sortBy", "sort_by"},
		{"order", "order"},
	} {
		onePageCrmSetQueryString(query, input, field[0], field[1])
	}
	onePageCrmSetQueryInteger(query, input, "page", "page")
	onePageCrmSetQueryInteger(query, input, "perPage", "per_page")
}

func onePageCrmDealsQuery(query url.Values, input map[string]any) {
	for _, field := range [][2]string{
		{"search", "search"},
		{"status", "status"},
		{"ownerId", "owner_id"},
		{"contactId", "contact_id"},
		{"companyId", "company_id"},
		{"tag", "tag"},
		{"filterId", "filter_id"},
		{"sortBy", "sort_by"},
		{"order", "order"},
	} {
		onePageCrmSetQueryString(query, input, field[0], field[1])
	}
	onePageCrmSetQueryInteger(query, input, "page", "page")
	onePageCrmSetQueryInteger(query, input, "perPage", "per_page")
	onePageCrmSetQueryInteger(query, input, "stage", "stage")
}

func onePageCrmSetQueryString(query url.Values, input map[string]any, field, name string) {
	value, _ := input[field].(string)
	if value = strings.TrimSpace(value); value != "" {
		query.Set(name, value)
	}
}

// onePageCrmSetQueryInteger mirrors the upstream optionalInteger cast: only a
// JSON integer is sent, any other type is dropped rather than rejected.
func onePageCrmSetQueryInteger(query url.Values, input map[string]any, field, name string) {
	switch value := input[field].(type) {
	case float64:
		if value == math.Trunc(value) {
			query.Set(name, strconv.FormatFloat(value, 'f', -1, 64))
		}
	case int:
		query.Set(name, strconv.Itoa(value))
	}
}

// onePageCrmCompact renames input fields to OnePageCRM's snake_case body
// fields, dropping absent ones exactly like the upstream compactObject.
func onePageCrmCompact(input map[string]any, fields [][2]string) map[string]any {
	body := make(map[string]any, len(fields))
	for _, field := range fields {
		if value, ok := input[field[0]]; ok {
			body[field[1]] = value
		}
	}

	return body
}

func onePageCrmListResult(raw []byte, collectionKey string) (map[string]any, error) {
	body, err := providers.ProviderJSONObject(raw, "OnePageCRM")
	if err != nil {
		return nil, err
	}
	data, err := onePageCrmObject(body["data"], "data")
	if err != nil {
		return nil, err
	}
	records, err := onePageCrmCollection(data[collectionKey], strings.TrimSuffix(collectionKey, "s"))
	if err != nil {
		return nil, err
	}
	result := map[string]any{collectionKey: records, "raw": body}
	for _, field := range [][2]string{
		{"total_count", "totalCount"},
		{"page", "page"},
		{"per_page", "perPage"},
		{"max_page", "maxPage"},
	} {
		value, ok := data[field[0]]
		if !ok {
			continue
		}
		number, err := onePageCrmOptionalInteger(value, field[0])
		if err != nil {
			return nil, err
		}
		result[field[1]] = number
	}

	return result, nil
}

func onePageCrmRecordResult(raw []byte, wrapperKey string) (map[string]any, error) {
	body, err := providers.ProviderJSONObject(raw, "OnePageCRM")
	if err != nil {
		return nil, err
	}
	data, err := onePageCrmObject(body["data"], "data")
	if err != nil {
		return nil, err
	}
	record, err := onePageCrmObject(data[wrapperKey], wrapperKey)
	if err != nil {
		return nil, err
	}

	return map[string]any{wrapperKey: record, "raw": body}, nil
}

func onePageCrmCollection(value any, wrapperKey string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OnePageCRM returned an invalid %s list.", wrapperKey)
	}
	records := make([]any, 0, len(items))
	for _, item := range items {
		wrapper, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OnePageCRM returned an invalid %s item.", wrapperKey)
		}
		record := wrapper
		if inner, exists := wrapper[wrapperKey]; exists && inner != nil {
			nested, ok := inner.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "OnePageCRM returned an invalid %s item.", wrapperKey)
			}
			record = nested
		}
		object, err := onePageCrmObject(record, wrapperKey)
		if err != nil {
			return nil, err
		}
		records = append(records, object)
	}

	return records, nil
}

func onePageCrmObject(value any, label string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OnePageCRM returned an invalid %s payload.", label)
	}

	return object, nil
}

func onePageCrmOptionalInteger(value any, field string) (int, error) {
	switch number := value.(type) {
	case int:
		return number, nil
	case float64:
		if number == math.Trunc(number) {
			return int(number), nil
		}
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "OnePageCRM returned an invalid %s payload.", field)
}

func onePageCrmStatusError(raw []byte, status int) error {
	message := onePageCrmErrorMessage(raw)
	if message == "" {
		message = fmt.Sprintf("OnePageCRM API request failed with status %d.", status)
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		// 401/403 stay provider errors (issue #45); 429 becomes rate_limited.
		return providers.ProviderStatusError(status, message)
	}
}

func onePageCrmErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	body, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := body["message"].(string); ok && message != "" {
		return message
	}
	switch value := body["error"].(type) {
	case string:
		if value != "" {
			return value
		}
	case map[string]any:
		if message, ok := value["message"].(string); ok && message != "" {
			return message
		}
	}
	if errors, ok := body["errors"].([]any); ok {
		for _, item := range errors {
			if message, ok := item.(string); ok {
				return message
			}
		}
	}

	return ""
}

// onePageCrmProxy forwards caller requests to OnePageCRM with the Basic auth
// derived from the Connection credential.
type onePageCrmProxy struct {
	executor *onePageCrmExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewOnePageCrmProxy() *onePageCrmProxy {
	return &onePageCrmProxy{
		executor: &onePageCrmExecutor{client: http.DefaultClient, baseURL: onePageCrmAPIBaseURL},
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
}

func (p *onePageCrmProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := p.executor.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": p.executor.baseURL,
		"apiKey":  credential.APIKey,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The OnePageCRM Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	forward := *p.forward
	forward.Headers = func(apiKey string) map[string]string {
		return map[string]string{
			"authorization": onePageCrmAuthorization(onePageCrmCredential{UserID: credential.UserID, APIKey: apiKey}),
			"user-agent":    providers.ProviderUserAgent,
		}
	}

	return forward.Proxy(ctx, req)
}
