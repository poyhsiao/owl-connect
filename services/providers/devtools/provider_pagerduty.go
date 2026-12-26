package devtools

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const (
	pagerdutyAPIBaseURL   = "https://api.pagerduty.com"
	pagerdutyAcceptHeader = "application/vnd.pagerduty+json;version=2"
)

type pagerdutyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPagerdutyExecutor() *pagerdutyExecutor {
	return &pagerdutyExecutor{client: http.DefaultClient, baseURL: pagerdutyAPIBaseURL}
}

func (e *pagerdutyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PagerDuty", providers.APIKeyHeader("Authorization", "Token token="))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	from := ""
	resultKey := ""
	listKey := ""
	switch req.ActionID {
	case "pagerduty.get_current_user":
		path = "/users/me"
		resultKey = "user"
	case "pagerduty.list_incidents":
		path = "/incidents"
		listKey = "incidents"
		query = pagerdutyQuery(input, []string{"statuses", "service_ids", "team_ids", "user_ids", "urgencies", "include"}, []string{"since", "until", "sort_by", "total", "limit", "offset"})
	case "pagerduty.get_incident":
		id, err := providers.ProviderInputString(input, "incident_id")
		if err != nil {
			return nil, err
		}
		path = "/incidents/" + providers.JSEncode(id)
		query = pagerdutyQuery(input, []string{"include"}, nil)
		resultKey = "incident"
	case "pagerduty.update_incident":
		id, err := providers.ProviderInputString(input, "incident_id")
		if err != nil {
			return nil, err
		}
		from, err = providers.ProviderInputString(input, "from")
		if err != nil {
			return nil, err
		}
		incident, ok := input["incident"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "incident must be an object.")
		}
		method = http.MethodPut
		path = "/incidents/" + providers.JSEncode(id)
		body = map[string]any{"incident": providers.ProviderCompactMap(incident)}
		resultKey = "incident"
	case "pagerduty.acknowledge_incident", "pagerduty.resolve_incident":
		id, err := providers.ProviderInputString(input, "incident_id")
		if err != nil {
			return nil, err
		}
		from, err = providers.ProviderInputString(input, "from")
		if err != nil {
			return nil, err
		}
		status := "acknowledged"
		incident := map[string]any{"type": "incident_reference", "status": status}
		if req.ActionID == "pagerduty.resolve_incident" {
			status = "resolved"
			incident["status"] = status
			if resolution := providers.ProviderOptionalString(input, "resolution"); resolution != "" {
				incident["resolution"] = resolution
			}
		}
		method = http.MethodPut
		path = "/incidents/" + providers.JSEncode(id)
		body = map[string]any{"incident": incident}
		resultKey = "incident"
	case "pagerduty.list_on_calls":
		path = "/oncalls"
		listKey = "oncalls"
		query = pagerdutyQuery(input, []string{"user_ids", "escalation_policy_ids", "schedule_ids", "include"}, []string{"since", "until", "earliest", "limit", "offset"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"accept":        pagerdutyAcceptHeader,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	if from != "" {
		headers["From"] = from
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(pagerdutyStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "PagerDuty returned an invalid JSON payload."), secret)
	}
	if listKey != "" {
		items, _ := record[listKey].([]any)
		if items == nil {
			items = []any{}
		}
		result := map[string]any{listKey: items, "pagination": pagerdutyPagination(record)}
		if listKey == "oncalls" {
			result["onCalls"] = items
		}
		return result, nil
	}
	object, _ := record[resultKey].(map[string]any)
	if object == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "PagerDuty %s was missing from the response.", resultKey), secret)
	}

	return map[string]any{resultKey: object}, nil
}

func pagerdutyQuery(input map[string]any, arrays, scalars []string) url.Values {
	query := url.Values{}
	for _, key := range arrays {
		if items, _, err := providers.ProviderStringList(input, key); err == nil {
			for _, item := range items {
				query.Add(key+"[]", item)
			}
		}
	}
	for _, key := range scalars {
		if value, present := input[key]; present && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}

	return query
}

func pagerdutyPagination(record map[string]any) map[string]any {
	limit, _ := providers.ProviderInteger(record["limit"])
	offset, _ := providers.ProviderInteger(record["offset"])
	more, _ := record["more"].(bool)
	total, hasTotal := providers.ProviderInteger(record["total"])
	result := map[string]any{"limit": limit, "offset": offset, "more": more}
	if hasTotal {
		result["total"] = total
	}

	return result
}

func pagerdutyStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
