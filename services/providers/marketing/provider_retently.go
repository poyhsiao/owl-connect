package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const retentlyBaseURL = "https://app.retently.com"

type retentlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRetentlyExecutor() *retentlyExecutor {
	return &retentlyExecutor{client: http.DefaultClient, baseURL: retentlyBaseURL}
}

func (e *retentlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Retently", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, query := http.MethodGet, "", url.Values{}
	var body any
	switch req.ActionID {
	case "retently.get_account_status":
		path = "/api/v2/ping"
	case "retently.list_customers":
		path = "/api/v2/customers"
		retentlyListQuery(query, input, false)
	case "retently.get_customer":
		id, err := providers.ProviderInputString(input, "customerId")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/customers/" + providers.JSEncode(id)
	case "retently.list_feedback":
		path = "/api/v2/feedback"
		retentlyListQuery(query, input, true)
	case "retently.get_feedback":
		id, err := providers.ProviderInputString(input, "feedbackId")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/feedback/" + providers.JSEncode(id)
	case "retently.list_templates":
		path = "/api/v2/templates"
	case "retently.get_template":
		id, err := providers.ProviderInputString(input, "templateId")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/templates/" + providers.JSEncode(id)
	case "retently.list_campaigns":
		path = "/api/v2/campaigns"
	case "retently.upsert_customers":
		items, ok := input["subscribers"].([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "subscribers must be a non-empty array.")
		}
		method, path, body = http.MethodPost, "/api/v2/customers", map[string]any{"subscribers": items}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Retently")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(retentlyStatusError(status, payload), secret)
	}
	data, _ := payload["data"].(map[string]any)
	switch req.ActionID {
	case "retently.get_account_status":
		return map[string]any{
			"account": retentlyNested(data, "account"), "plan": retentlyNested(data, "plan"),
			"usage": retentlyNested(data, "usage"), "cache": retentlyNested(data, "cache"), "raw": payload,
		}, nil
	case "retently.list_customers", "retently.upsert_customers":
		items := retentlyRecordList(retentlyNested(payload, "subscribers"))
		if len(items) == 0 {
			items = retentlyRecordList(retentlyNested(payload, "customers"))
		}
		if len(items) == 0 && retentlyLooksLikeCustomer(data) {
			items = []any{data}
		}
		return map[string]any{"customers": items, "pagination": retentlyPagination(payload, data), "raw": payload}, nil
	case "retently.get_customer":
		items := retentlyRecordList(retentlyNested(payload, "subscribers"))
		if len(items) == 0 {
			items = retentlyRecordList(retentlyNested(payload, "customers"))
		}
		var customer any
		if len(items) > 0 {
			customer = items[0]
		} else {
			customer = data
		}
		return map[string]any{"customer": customer, "raw": payload}, nil
	case "retently.list_feedback":
		items := retentlyRecordList(retentlyNested(payload, "responses"))
		return map[string]any{"feedback": items, "pagination": retentlyPagination(payload, data), "raw": payload}, nil
	case "retently.get_feedback":
		items := retentlyRecordList(retentlyNested(payload, "responses"))
		var feedback any
		if len(items) > 0 {
			feedback = items[0]
		} else {
			feedback = data
		}
		return map[string]any{"feedback": feedback, "raw": payload}, nil
	case "retently.list_templates":
		return map[string]any{"templates": retentlyRecordList(retentlyNested(payload, "templates")), "raw": payload}, nil
	case "retently.get_template":
		return map[string]any{"template": data, "raw": payload}, nil
	default:
		return map[string]any{"campaigns": retentlyRecordList(retentlyNested(payload, "campaigns")), "raw": payload}, nil
	}
}

func retentlyListQuery(query url.Values, input map[string]any, feedback bool) {
	fields := []string{"email", "page", "limit", "sort", "startDate", "endDate", "match"}
	if feedback {
		fields = append(fields, "customerId", "campaignId")
	}
	for _, key := range fields {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	filters, ok := input["attributes"].([]any)
	if !ok {
		return
	}
	for index, item := range filters {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := object["name"].(string)
		op, _ := object["op"].(string)
		value := providers.ProviderStringValue(object["value"])
		if name == "" || op == "" || value == "" {
			continue
		}
		query.Set("attributes["+strconv.Itoa(index)+"][name]", name)
		query.Set("attributes["+strconv.Itoa(index)+"][op]", op)
		query.Set("attributes["+strconv.Itoa(index)+"][value]", value)
	}
}

func retentlyStatusError(status int, payload any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "Retently request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}

func retentlyNested(payload map[string]any, key string) any {
	if data, ok := payload["data"].(map[string]any); ok {
		if value, exists := data[key]; exists {
			return value
		}
	}

	return payload[key]
}

func retentlyRecordList(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(map[string]any); ok {
			out = append(out, item)
		}
	}

	return out
}

func retentlyPagination(payload, data map[string]any) map[string]any {
	out := map[string]any{}
	for _, key := range []string{"page", "pages", "limit", "total"} {
		value := retentlyOptionalInt(data[key])
		if value == nil {
			value = retentlyOptionalInt(payload[key])
		}
		out[key] = value
	}
	sortValue := data["sort"]
	if sortValue == nil {
		sortValue = payload["sort"]
	}
	if text, ok := sortValue.(string); ok {
		out["sort"] = text
	} else {
		out["sort"] = nil
	}

	return out
}

func retentlyOptionalInt(value any) any {
	if n, ok := providers.ProviderInteger(value); ok {
		return n
	}
	if text, ok := value.(string); ok {
		if n, err := strconv.Atoi(text); err == nil {
			return n
		}
	}

	return nil
}

func retentlyLooksLikeCustomer(data map[string]any) bool {
	if len(data) == 0 {
		return false
	}
	for _, key := range []string{"page", "pages", "limit", "sort", "total"} {
		if _, ok := data[key]; !ok {
			return true
		}
	}

	return false
}
