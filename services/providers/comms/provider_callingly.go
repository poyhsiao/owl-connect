package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const callinglyAPIBaseURL = "https://api.callingly.com"

type callinglyExecutor struct {
	client *http.Client
	apiURL string
}

func NewCallinglyExecutor() *callinglyExecutor {
	return &callinglyExecutor{client: http.DefaultClient, apiURL: callinglyAPIBaseURL}
}

func (e *callinglyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "callingly.get_call":
		id, err := callinglyRequiredInt(req.Input, "callId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodGet, path: "/v1/calls/" + strconv.Itoa(id)})
		if err != nil {
			return nil, err
		}

		return callinglyObjectField(payload, "call", "call")
	case "callingly.list_calls":
		query := url.Values{}
		callinglySetTrimmed(query, "start", req.Input, "start")
		callinglySetTrimmed(query, "end", req.Input, "end")
		callinglySetInt(query, "team_id", req.Input, "teamId")
		callinglySetInt(query, "account_id", req.Input, "accountId")
		callinglySetInt(query, "limit", req.Input, "limit")
		callinglySetInt(query, "page", req.Input, "page")
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodGet, path: "/v1/calls", query: query})
		if err != nil {
			return nil, err
		}

		return callinglyDataField(payload, "calls")
	case "callingly.create_call":
		body := map[string]any{}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "account_id"); err == nil && ok {
			body["account_id"] = value
		}
		teamID, err := callinglyRequiredInt(req.Input, "team_id")
		if err != nil {
			return nil, err
		}
		body["team_id"] = teamID
		for _, field := range []string{"first_name", "last_name", "phone_number"} {
			value, err := callinglyRequiredString(req.Input, field)
			if err != nil {
				return nil, err
			}
			body[field] = value
		}
		for _, field := range []string{"email", "company", "category", "source", "scheduled_at"} {
			if value := callinglyTrimmed(req.Input, field); value != "" {
				body[field] = value
			}
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "crm_id"); err == nil && ok {
			body["crm_id"] = value
		}
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodPost, path: "/v1/calls", body: body})
		if err != nil {
			return nil, err
		}

		return callinglyObjectField(payload, "call", "created call")
	case "callingly.list_leads":
		query := url.Values{}
		callinglySetTrimmed(query, "start", req.Input, "start")
		callinglySetTrimmed(query, "end", req.Input, "end")
		callinglySetTrimmed(query, "phone_number", req.Input, "phone_number")
		callinglySetInt(query, "account_id", req.Input, "accountId")
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodGet, path: "/v1/leads", query: query})
		if err != nil {
			return nil, err
		}

		return callinglyDataField(payload, "leads")
	case "callingly.get_lead":
		id, err := callinglyRequiredInt(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodGet, path: "/v1/leads/" + strconv.Itoa(id)})
		if err != nil {
			return nil, err
		}

		return callinglyObjectField(payload, "lead", "lead")
	case "callingly.update_lead":
		id, err := callinglyRequiredInt(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "id"); err == nil && ok {
			body["id"] = value
		}
		for _, field := range []string{"fname", "lname", "email", "phone_number", "source", "company", "status"} {
			if value := callinglyTrimmed(req.Input, field); value != "" {
				body[field] = value
			}
		}
		callinglySetNullable(body, req.Input, "result")
		callinglySetNullable(body, req.Input, "stage")
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "is_stopped"); err == nil && ok {
			body["is_stopped"] = value
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "is_blocked"); err == nil && ok {
			body["is_blocked"] = value
		}
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodPut, path: "/v1/leads/" + strconv.Itoa(id), body: body})
		if err != nil {
			return nil, err
		}

		return callinglyObjectField(payload, "lead", "updated lead")
	case "callingly.delete_lead":
		id, err := callinglyRequiredInt(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodDelete, path: "/v1/leads/" + strconv.Itoa(id)})
		if err != nil {
			return nil, err
		}
		record, err := callinglyObject(payload, "delete lead response")
		if err != nil {
			return nil, err
		}
		success, ok := record["success"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "success is missing.")
		}

		return map[string]any{"success": success}, nil
	case "callingly.list_teams":
		query := url.Values{}
		callinglySetInt(query, "account_id", req.Input, "accountId")
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodGet, path: "/v1/teams", query: query})
		if err != nil {
			return nil, err
		}

		return callinglyDataField(payload, "teams")
	case "callingly.get_team":
		id, err := callinglyRequiredInt(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodGet, path: "/v1/teams/" + strconv.Itoa(id)})
		if err != nil {
			return nil, err
		}

		return callinglyObjectField(payload, "team", "team")
	case "callingly.list_team_agents":
		id, err := callinglyRequiredInt(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodGet, path: "/v1/teams/" + strconv.Itoa(id) + "/agents"})
		if err != nil {
			return nil, err
		}
		record, err := callinglyObject(payload, "team agents payload")
		if err != nil {
			return nil, err
		}
		agents, err := callinglyArray(record["agents"], "team agents")
		if err != nil {
			return nil, err
		}

		return map[string]any{"agents": agents}, nil
	case "callingly.list_agents":
		query := url.Values{}
		callinglySetInt(query, "account_id", req.Input, "account_id")
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodGet, path: "/v1/agents", query: query})
		if err != nil {
			return nil, err
		}

		return callinglyDataField(payload, "agents")
	case "callingly.get_agent_schedule":
		id, err := callinglyRequiredInt(req.Input, "agentId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, req.Credentials, callinglyCall{method: http.MethodGet, path: "/v1/agents/" + strconv.Itoa(id) + "/schedule"})
		if err != nil {
			return nil, err
		}
		schedule, err := callinglyArray(payload, "agent schedule")
		if err != nil {
			return nil, err
		}

		return map[string]any{"schedule": schedule}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

type callinglyCall struct {
	method string
	path   string
	query  url.Values
	body   map[string]any
}

func (e *callinglyExecutor) call(ctx context.Context, credentials string, call callinglyCall) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Callingly", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	target := strings.TrimRight(e.apiURL, "/") + call.path
	if len(call.query) > 0 {
		target += "?" + call.query.Encode()
	}
	providerCall := providers.ProviderCall{
		Method:  call.method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if call.body != nil {
		providerCall.Body = call.body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providerCall)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := callinglyErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Callingly request failed with %d", status)
		}
		message = providers.ProviderRedactKey(message, secret)
		switch status {
		case http.StatusBadRequest, http.StatusUnprocessableEntity:
			return nil, providers.ProviderStatusError(http.StatusBadRequest, message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	return payload, nil
}

func callinglyErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "error_message"} {
		if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}

func callinglyObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an object.", label)
	}

	return record, nil
}

func callinglyArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an array.", label)
	}

	return items, nil
}

func callinglyObjectField(payload any, field, label string) (map[string]any, error) {
	record, err := callinglyObject(payload, label)
	if err != nil {
		return nil, err
	}

	return map[string]any{field: record}, nil
}

func callinglyDataField(payload any, label string) (map[string]any, error) {
	record, err := callinglyObject(payload, label+" payload")
	if err != nil {
		return nil, err
	}
	data, err := callinglyArray(record["data"], label+" data")
	if err != nil {
		return nil, err
	}

	return map[string]any{"data": data}, nil
}

func callinglyTrimmed(input map[string]any, name string) string {
	return strings.TrimSpace(providers.ProviderOptionalString(input, name))
}

func callinglySetTrimmed(query url.Values, key string, input map[string]any, name string) {
	if value := callinglyTrimmed(input, name); value != "" {
		query.Set(key, value)
	}
}

func callinglySetInt(query url.Values, key string, input map[string]any, name string) {
	if value, ok, err := providers.ProviderOptionalInt(input, name); err == nil && ok {
		query.Set(key, strconv.Itoa(value))
	}
}

func callinglySetNullable(body map[string]any, input map[string]any, name string) {
	value, ok := input[name]
	if !ok {
		return
	}
	if value == nil {
		body[name] = nil
		return
	}
	if text, ok := value.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			body[name] = trimmed
		}
	}
}

func callinglyRequiredInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return value, nil
}

func callinglyRequiredString(input map[string]any, name string) (string, error) {
	value := callinglyTrimmed(input, name)
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return value, nil
}

type callinglyProxy struct {
	executor *callinglyExecutor
}

func NewCallinglyProxy() *callinglyProxy {
	return &callinglyProxy{executor: NewCallinglyExecutor()}
}

// Proxy forwards a caller request to Callingly with the Bearer token.
func (p *callinglyProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Callingly", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Callingly Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Bearer " + apiKey
		},
	}

	return forward.Proxy(ctx, req)
}
