package devtools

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

const betterStackAPIBaseURL = "https://uptime.betterstack.com"

// betterStackExecutor implements the Better Stack incident and metadata
// actions.
type betterStackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBetterStackExecutor() *betterStackExecutor {
	return &betterStackExecutor{client: http.DefaultClient, baseURL: betterStackAPIBaseURL}
}

func (e *betterStackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "better_stack.list_incidents", "better_stack.get_incident", "better_stack.create_incident",
		"better_stack.acknowledge_incident", "better_stack.escalate_incident",
		"better_stack.list_incident_comments", "better_stack.list_metadata":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Better Stack", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "better_stack.list_incidents":
		return e.listIncidents(ctx, req.Input, auth)
	case "better_stack.get_incident":
		return e.getIncident(ctx, req.Input, auth)
	case "better_stack.create_incident":
		return e.createIncident(ctx, req.Input, auth)
	case "better_stack.acknowledge_incident":
		return e.acknowledgeIncident(ctx, req.Input, auth)
	case "better_stack.escalate_incident":
		return e.escalateIncident(ctx, req.Input, auth)
	case "better_stack.list_incident_comments":
		return e.listIncidentComments(ctx, req.Input, auth)
	default:
		return e.listMetadata(ctx, req.Input, auth)
	}
}

func (e *betterStackExecutor) listIncidents(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	query := url.Values{}
	betterStackSetString(query, "team_name", input["team_name"])
	betterStackSetString(query, "from", input["from"])
	betterStackSetString(query, "to", input["to"])
	for _, field := range []string{"monitor_id", "heartbeat_id", "page", "per_page"} {
		value, err := betterStackPositiveInt(input, field)
		if err != nil {
			return nil, err
		}
		if value > 0 {
			query.Set(field, strconv.Itoa(value))
		}
	}
	betterStackSetBool(query, "resolved", input["resolved"])
	betterStackSetBool(query, "acknowledged", input["acknowledged"])

	payload, err := e.request(ctx, http.MethodGet, "/api/v3/incidents", query, nil, auth, false)
	if err != nil {
		return nil, err
	}
	body, err := betterStackObject(payload, "better_stack incidents response")
	if err != nil {
		return nil, err
	}
	incidents, err := betterStackArray(body["data"], "better_stack incidents response data")
	if err != nil {
		return nil, err
	}
	pagination, err := betterStackPagination(body["pagination"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"incidents": incidents, "pagination": pagination}, nil
}

func (e *betterStackExecutor) getIncident(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	incidentID, err := providers.ProviderInputString(input, "incident_id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodGet, "/api/v3/incidents/"+url.PathEscape(incidentID), nil, nil, auth, true)
	if err != nil {
		return nil, err
	}
	body, err := betterStackObject(payload, "better_stack incident response")
	if err != nil {
		return nil, err
	}
	incident, err := betterStackObject(body["data"], "better_stack incident resource")
	if err != nil {
		return nil, err
	}
	var included any
	if record, ok := body["included"].(map[string]any); ok {
		included = record
	}

	return map[string]any{"incident": incident, "included": included}, nil
}

func (e *betterStackExecutor) createIncident(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	summary, err := providers.ProviderInputString(input, "summary")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"summary": summary}
	for _, field := range []string{"team_name", "requester_email", "name", "description"} {
		if text := betterStackOptionalString(input[field]); text != "" {
			body[field] = text
		}
	}
	for _, field := range []string{"call", "sms", "email", "critical_alert"} {
		if value, ok := input[field].(bool); ok {
			body[field] = value
		}
	}
	teamWait, err := betterStackPositiveInt(input, "team_wait")
	if err != nil {
		return nil, err
	}
	if teamWait > 0 {
		body["team_wait"] = teamWait
	}
	if identifier := betterStackIdentifier(input["policy_id"]); identifier != nil {
		body["policy_id"] = identifier
	}
	if metadata, ok := input["metadata"].(map[string]any); ok {
		body["metadata"] = metadata
	}

	return e.incidentResponse(ctx, http.MethodPost, "/api/v3/incidents", nil, body, auth, "better_stack create incident response")
}

func (e *betterStackExecutor) acknowledgeIncident(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	incidentID, err := providers.ProviderInputString(input, "incident_id")
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if text := betterStackOptionalString(input["acknowledged_by"]); text != "" {
		body["acknowledged_by"] = text
	}

	return e.incidentResponse(ctx, http.MethodPost, "/api/v3/incidents/"+url.PathEscape(incidentID)+"/acknowledge", nil, body, auth, "better_stack acknowledge incident response")
}

func (e *betterStackExecutor) escalateIncident(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	incidentID, err := providers.ProviderInputString(input, "incident_id")
	if err != nil {
		return nil, err
	}
	escalationType, err := providers.ProviderInputString(input, "escalation_type")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"escalation_type": escalationType}
	for _, field := range []string{"user_email", "team_name"} {
		if text := betterStackOptionalString(input[field]); text != "" {
			body[field] = text
		}
	}
	for _, field := range []string{"user_id", "team_id", "schedule_id", "policy_id"} {
		value, err := betterStackPositiveInt(input, field)
		if err != nil {
			return nil, err
		}
		if value > 0 {
			body[field] = value
		}
	}
	for _, field := range []string{"call", "sms", "email", "push", "critical_alert"} {
		if value, ok := input[field].(bool); ok {
			body[field] = value
		}
	}
	if metadata, ok := input["metadata"].(map[string]any); ok {
		body["metadata"] = metadata
	}

	return e.incidentResponse(ctx, http.MethodPost, "/api/v3/incidents/"+url.PathEscape(incidentID)+"/escalate", nil, body, auth, "better_stack escalate incident response")
}

func (e *betterStackExecutor) listIncidentComments(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	incidentID, err := providers.ProviderInputString(input, "incident_id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodGet, "/api/v2/incidents/"+url.PathEscape(incidentID)+"/comments", nil, nil, auth, true)
	if err != nil {
		return nil, err
	}
	body, err := betterStackObject(payload, "better_stack incident comments response")
	if err != nil {
		return nil, err
	}
	comments, err := betterStackArray(body["data"], "better_stack incident comments response data")
	if err != nil {
		return nil, err
	}

	return map[string]any{"comments": comments}, nil
}

func (e *betterStackExecutor) listMetadata(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	query := url.Values{}
	for _, field := range []string{"team_name", "owner_id", "owner_type"} {
		betterStackSetString(query, field, input[field])
	}
	for _, field := range []string{"page", "per_page"} {
		value, err := betterStackPositiveInt(input, field)
		if err != nil {
			return nil, err
		}
		if value > 0 {
			query.Set(field, strconv.Itoa(value))
		}
	}

	payload, err := e.request(ctx, http.MethodGet, "/api/v3/metadata", query, nil, auth, false)
	if err != nil {
		return nil, err
	}
	body, err := betterStackObject(payload, "better_stack metadata response")
	if err != nil {
		return nil, err
	}
	metadata, err := betterStackArray(body["data"], "better_stack metadata response data")
	if err != nil {
		return nil, err
	}
	pagination, err := betterStackPagination(body["pagination"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"metadata": metadata, "pagination": pagination}, nil
}

func (e *betterStackExecutor) incidentResponse(ctx context.Context, method, path string, query url.Values, body map[string]any, auth providers.APIKeyAuth, label string) (any, error) {
	payload, err := e.request(ctx, method, path, query, body, auth, true)
	if err != nil {
		return nil, err
	}
	response, err := betterStackObject(payload, label)
	if err != nil {
		return nil, err
	}
	incident, err := betterStackObject(response["data"], "better_stack incident resource")
	if err != nil {
		return nil, err
	}

	return map[string]any{"incident": incident}, nil
}

func (e *betterStackExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, auth providers.APIKeyAuth, notFoundAsInvalidInput bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := betterStackPayload(raw)
	if status < 200 || status >= 300 {
		return nil, betterStackHTTPError(status, payload, notFoundAsInvalidInput, auth.HeaderValue)
	}

	return payload, nil
}

func betterStackPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return text
	}

	return value
}

func betterStackHTTPError(status int, payload any, notFoundAsInvalidInput bool, secret string) error {
	message := betterStackMessage(payload)
	if message == "" {
		message = fmt.Sprintf("better_stack request failed with status %d", status)
	}
	message = providers.ProviderRedactKey(message, secret)

	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderStatusError(status, message)
	}
	if status == http.StatusNotFound && !notFoundAsInvalidInput {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func betterStackMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		for _, name := range []string{"message", "error", "errors", "detail"} {
			if text, ok := value[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		if items, ok := value["errors"].([]any); ok {
			messages := make([]string, 0, len(items))
			for _, item := range items {
				switch typed := item.(type) {
				case string:
					if text := strings.TrimSpace(typed); text != "" {
						messages = append(messages, text)
					}
				case map[string]any:
					for _, name := range []string{"message", "detail", "title"} {
						if text, ok := typed[name].(string); ok && strings.TrimSpace(text) != "" {
							messages = append(messages, strings.TrimSpace(text))
							break
						}
					}
				}
			}
			if len(messages) > 0 {
				return strings.Join(messages, "; ")
			}
		}
	}

	return ""
}

func betterStackObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an object.", label)
	}

	return record, nil
}

func betterStackArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an array.", label)
	}

	return items, nil
}

func betterStackPagination(value any) (map[string]any, error) {
	record, err := betterStackObject(value, "better_stack pagination")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, field := range []string{"first", "last", "prev", "next"} {
		link, ok := record[field]
		if !ok || link == nil {
			out[field] = nil
			continue
		}
		text, ok := link.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "better_stack returned an invalid pagination link.")
		}
		out[field] = text
	}

	return out, nil
}

func betterStackPositiveInt(input map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	if value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return value, nil
}

func betterStackOptionalString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func betterStackIdentifier(value any) any {
	switch typed := value.(type) {
	case float64:
		return typed
	case string:
		if text := strings.TrimSpace(typed); text != "" {
			return text
		}
	}

	return nil
}

func betterStackSetString(query url.Values, name string, value any) {
	if text := betterStackOptionalString(value); text != "" {
		query.Set(name, text)
	}
}

func betterStackSetBool(query url.Values, name string, value any) {
	if flag, ok := value.(bool); ok {
		query.Set(name, strconv.FormatBool(flag))
	}
}

type betterStackProxy struct{}

func NewBetterStackProxy() *betterStackProxy {
	return &betterStackProxy{}
}

// Proxy forwards a caller request to the Better Stack API with a bearer token.
func (p *betterStackProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Better Stack")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": betterStackAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Better Stack Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{"Authorization": "Bearer " + apiKey, "accept": "application/json"}
		},
	}

	return forward.Proxy(ctx, req)
}
