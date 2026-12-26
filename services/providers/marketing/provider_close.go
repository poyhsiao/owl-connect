package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const closeBaseURL = "https://api.close.com/api/v1"

// closeExecutor implements the Close CRM lead, contact, task and opportunity actions.
type closeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCloseExecutor() *closeExecutor {
	return &closeExecutor{client: http.DefaultClient, baseURL: closeBaseURL}
}

func (e *closeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "close.list_leads", "close.get_lead", "close.create_lead", "close.update_lead",
		"close.list_contacts", "close.get_contact", "close.create_contact", "close.update_contact",
		"close.list_tasks", "close.get_task", "close.create_task", "close.update_task",
		"close.list_opportunities", "close.get_opportunity", "close.create_opportunity", "close.update_opportunity":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Close", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "close.list_leads":
		query, err := closeListQuery(input, nil)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodGet, "/lead/", query, nil)
		if err != nil {
			return nil, err
		}

		return closePaginated(payload, "leads")

	case "close.get_lead":
		id, err := providers.ProviderInputString(input, "leadId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		closeQueryFields(query, input)
		payload, err := e.call(ctx, auth, secret, http.MethodGet, "/lead/"+providers.JSEncode(id)+"/", query, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"lead": payload}, nil

	case "close.create_lead":
		body, err := closeLeadBody(input, false)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPost, "/lead/", nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"lead": payload}, nil

	case "close.update_lead":
		if err := closeRequireAnyField(input, "update_lead", "name", "description", "statusId", "url"); err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(input, "leadId")
		if err != nil {
			return nil, err
		}
		body, err := closeLeadBody(input, true)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPut, "/lead/"+providers.JSEncode(id)+"/", nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"lead": payload}, nil

	case "close.list_contacts":
		query, err := closeListQuery(input, map[string]string{"leadId": "lead_id"})
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodGet, "/contact/", query, nil)
		if err != nil {
			return nil, err
		}

		return closePaginated(payload, "contacts")

	case "close.get_contact":
		id, err := providers.ProviderInputString(input, "contactId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		closeQueryFields(query, input)
		payload, err := e.call(ctx, auth, secret, http.MethodGet, "/contact/"+providers.JSEncode(id)+"/", query, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"contact": payload}, nil

	case "close.create_contact":
		body, err := closeContactBody(input, false)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPost, "/contact/", nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"contact": payload}, nil

	case "close.update_contact":
		if err := closeRequireAnyField(input, "update_contact", "name", "title", "emails", "phones", "urls"); err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(input, "contactId")
		if err != nil {
			return nil, err
		}
		body, err := closeContactBody(input, true)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPut, "/contact/"+providers.JSEncode(id)+"/", nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"contact": payload}, nil

	case "close.list_tasks":
		query, err := closeListQuery(input, map[string]string{"leadId": "lead_id", "assignedTo": "assigned_to", "view": "view"})
		if err != nil {
			return nil, err
		}
		closeQueryBool(query, input, "isComplete", "is_complete")
		payload, err := e.call(ctx, auth, secret, http.MethodGet, "/task/", query, nil)
		if err != nil {
			return nil, err
		}

		return closePaginated(payload, "tasks")

	case "close.get_task":
		id, err := providers.ProviderInputString(input, "taskId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		closeQueryFields(query, input)
		payload, err := e.call(ctx, auth, secret, http.MethodGet, "/task/"+providers.JSEncode(id)+"/", query, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"task": payload}, nil

	case "close.create_task":
		body, err := closeTaskBody(input, false)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPost, "/task/", nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"task": payload}, nil

	case "close.update_task":
		if err := closeRequireAnyField(input, "update_task", "text", "assignedTo", "date", "dueDate", "isComplete", "isDateless"); err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(input, "taskId")
		if err != nil {
			return nil, err
		}
		body, err := closeTaskBody(input, true)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPut, "/task/"+providers.JSEncode(id)+"/", nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"task": payload}, nil

	case "close.list_opportunities":
		query, err := closeListQuery(input, map[string]string{
			"leadId": "lead_id", "userId": "user_id", "statusId": "status_id", "statusType": "status_type",
			"valuePeriod": "value_period", "query": "query", "leadQuery": "lead_query", "orderBy": "_order_by",
		})
		if err != nil {
			return nil, err
		}
		closeQueryBool(query, input, "isStalled", "is_stalled")
		payload, err := e.call(ctx, auth, secret, http.MethodGet, "/opportunity/", query, nil)
		if err != nil {
			return nil, err
		}

		return closePaginated(payload, "opportunities")

	case "close.get_opportunity":
		id, err := providers.ProviderInputString(input, "opportunityId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		closeQueryFields(query, input)
		payload, err := e.call(ctx, auth, secret, http.MethodGet, "/opportunity/"+providers.JSEncode(id)+"/", query, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"opportunity": payload}, nil

	case "close.create_opportunity":
		body, err := closeOpportunityBody(input, false)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPost, "/opportunity/", nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"opportunity": payload}, nil

	default: // close.update_opportunity
		if err := closeRequireAnyField(input, "update_opportunity", "contactId", "userId", "statusId", "confidence", "note", "value", "valuePeriod", "dateWon"); err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(input, "opportunityId")
		if err != nil {
			return nil, err
		}
		body, err := closeOpportunityBody(input, true)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPut, "/opportunity/"+providers.JSEncode(id)+"/", nil, body)
		if err != nil {
			return nil, err
		}

		return map[string]any{"opportunity": payload}, nil
	}
}

func (e *closeExecutor) call(
	ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body map[string]any,
) (map[string]any, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Close returned an empty response")
	}
	payload, err := providers.ProviderJSONObject(raw, "Close")
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Close returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, closeStatusError(status, providers.ProviderRedactKey(closeErrorMessage(payload), secret))
	}

	return payload, nil
}

func closeErrorMessage(payload map[string]any) string {
	for _, name := range []string{"error", "message"} {
		if message, ok := payload[name].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}

func closeStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Close request failed with status " + strconv.Itoa(status)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func closePaginated(payload map[string]any, key string) (map[string]any, error) {
	data, ok := payload["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "data must be an array.")
	}
	items := make([]any, 0, len(data))
	for index, item := range data {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "data[%d] must be an object.", index)
		}
		items = append(items, record)
	}
	hasMore, _ := payload["has_more"].(bool)

	return map[string]any{key: items, "hasMore": hasMore}, nil
}

func closeListQuery(input map[string]any, stringsToSet map[string]string) (url.Values, error) {
	query := url.Values{}
	limit, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return nil, err
	}
	if ok {
		query.Set("_limit", strconv.Itoa(limit))
	}
	skip, ok, err := providers.ProviderOptionalInt(input, "skip")
	if err != nil {
		return nil, err
	}
	if ok {
		query.Set("_skip", strconv.Itoa(skip))
	}
	for inputName, queryName := range stringsToSet {
		if value, ok := input[inputName].(string); ok {
			query.Set(queryName, value)
		}
	}
	closeQueryFields(query, input)

	return query, nil
}

func closeQueryBool(query url.Values, input map[string]any, inputName, queryName string) {
	if value, ok := input[inputName].(bool); ok {
		query.Set(queryName, strconv.FormatBool(value))
	}
}

func closeQueryFields(query url.Values, input map[string]any) {
	fields, ok := input["includeFields"].([]any)
	if !ok {
		return
	}
	names := make([]string, 0, len(fields))
	for _, field := range fields {
		if name, ok := field.(string); ok {
			names = append(names, name)
		}
	}
	query.Set("_fields", strings.Join(names, ","))
}

func closeRequireAnyField(input map[string]any, action string, fields ...string) error {
	for _, field := range fields {
		if _, ok := input[field]; ok {
			return nil
		}
	}

	return contract.Errorf(contract.ErrInvalidInput, "%s requires at least one writable field", action)
}

func closeLeadBody(input map[string]any, isUpdate bool) (map[string]any, error) {
	body := map[string]any{}
	if !isUpdate {
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		body["name"] = name
	}
	if name, ok := input["name"].(string); ok {
		body["name"] = name
	}
	for _, field := range []struct{ input, body string }{
		{"description", "description"}, {"statusId", "status_id"}, {"url", "url"},
	} {
		if value, ok := input[field.input].(string); ok {
			body[field.body] = value
		}
	}
	if addresses, ok := input["addresses"].([]any); ok {
		built := make([]any, 0, len(addresses))
		for index, item := range addresses {
			address, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "addresses[%d] must be an object.", index)
			}
			built = append(built, closeLeadAddress(address))
		}
		body["addresses"] = built
	}
	if contacts, ok := input["contacts"].([]any); ok {
		built := make([]any, 0, len(contacts))
		for index, item := range contacts {
			contact, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "contacts[%d] must be an object.", index)
			}
			nested, err := closeNestedLeadContact(contact)
			if err != nil {
				return nil, err
			}
			built = append(built, nested)
		}
		body["contacts"] = built
	}

	return body, nil
}

func closeContactBody(input map[string]any, isUpdate bool) (map[string]any, error) {
	body := map[string]any{}
	if !isUpdate {
		leadID, err := providers.ProviderInputString(input, "leadId")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		body["lead_id"], body["name"] = leadID, name
	}
	if name, ok := input["name"].(string); ok {
		body["name"] = name
	}
	if title, ok := input["title"].(string); ok {
		body["title"] = title
	}
	for _, field := range []struct {
		input, body, value string
	}{
		{"emails", "emails", "email"}, {"phones", "phones", "phone"}, {"urls", "urls", "url"},
	} {
		items, ok := input[field.input].([]any)
		if !ok {
			continue
		}
		built := make([]any, 0, len(items))
		for index, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "%s[%d] must be an object.", field.input, index)
			}
			value, err := providers.ProviderInputString(record, field.value)
			if err != nil {
				return nil, err
			}
			entry := map[string]any{field.value: value}
			if label, ok := record["type"].(string); ok {
				entry["type"] = label
			}
			built = append(built, entry)
		}
		body[field.body] = built
	}

	return body, nil
}

func closeLeadAddress(input map[string]any) map[string]any {
	out := map[string]any{}
	for _, field := range []struct{ input, body string }{
		{"label", "label"}, {"address1", "address_1"}, {"address2", "address_2"}, {"city", "city"},
		{"state", "state"}, {"zipcode", "zipcode"}, {"country", "country"},
	} {
		if value, ok := input[field.input].(string); ok {
			out[field.body] = value
		}
	}

	return out
}

func closeNestedLeadContact(input map[string]any) (map[string]any, error) {
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"name": name}
	if title, ok := input["title"].(string); ok {
		out["title"] = title
	}
	for _, field := range []struct{ input, value string }{{"emails", "email"}, {"phones", "phone"}} {
		items, ok := input[field.input].([]any)
		if !ok {
			continue
		}
		built := make([]any, 0, len(items))
		for index, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "contacts.%s[%d] must be an object.", field.input, index)
			}
			value, err := providers.ProviderInputString(record, field.value)
			if err != nil {
				return nil, err
			}
			entry := map[string]any{field.value: value}
			if label, ok := record["type"].(string); ok {
				entry["type"] = label
			}
			built = append(built, entry)
		}
		out[field.input] = built
	}

	return out, nil
}

func closeTaskBody(input map[string]any, isUpdate bool) (map[string]any, error) {
	body := map[string]any{}
	if !isUpdate {
		leadID, err := providers.ProviderInputString(input, "leadId")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		body["_type"], body["lead_id"], body["text"] = "lead", leadID, text
	}
	if text, ok := input["text"].(string); ok {
		body["text"] = text
	}
	for _, field := range []struct{ input, body string }{
		{"assignedTo", "assigned_to"}, {"date", "date"}, {"dueDate", "due_date"},
	} {
		if value, ok := input[field.input].(string); ok {
			body[field.body] = value
		}
	}
	for _, field := range []struct{ input, body string }{{"isComplete", "is_complete"}, {"isDateless", "is_dateless"}} {
		if value, ok := input[field.input].(bool); ok {
			body[field.body] = value
		}
	}

	return body, nil
}

func closeOpportunityBody(input map[string]any, isUpdate bool) (map[string]any, error) {
	body := map[string]any{}
	if !isUpdate {
		leadID, err := providers.ProviderInputString(input, "leadId")
		if err != nil {
			return nil, err
		}
		body["lead_id"] = leadID
	}
	for _, field := range []struct{ input, body string }{
		{"contactId", "contact_id"}, {"userId", "user_id"}, {"statusId", "status_id"},
		{"note", "note"}, {"valuePeriod", "value_period"}, {"dateWon", "date_won"},
	} {
		if value, ok := input[field.input].(string); ok {
			body[field.body] = value
		}
	}
	for _, field := range []struct{ input, body string }{{"confidence", "confidence"}, {"value", "value"}} {
		switch value := input[field.input].(type) {
		case int:
			body[field.body] = value
		case float64:
			if value == math.Trunc(value) {
				if value < float64(math.MinInt) || value >= float64(math.MaxInt) {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s is outside the supported range.", field.input)
				}
				body[field.body] = int(value)
			}
		}
	}

	return body, nil
}

type closeProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewCloseProxy() *closeProxy {
	return &closeProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"))
		},
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json"}
		},
	}}
}

func closeForwardedCredential(apiKey string) (string, error) {
	raw, err := json.Marshal(map[string]string{"baseUrl": closeBaseURL, "apiKey": apiKey})
	if err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Close Connection credential is invalid.")
	}

	return string(raw), nil
}

func (p *closeProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Close")
	if err != nil {
		return nil, err
	}
	forwarded, err := closeForwardedCredential(apiKey)
	if err != nil {
		return nil, err
	}
	req.Credentials = forwarded
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
