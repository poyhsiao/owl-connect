package ai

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

const bolnaAPIBaseURL = "https://api.bolna.ai"

// bolnaExecutor implements the Bolna user, agent and execution actions.
type bolnaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBolnaExecutor() *bolnaExecutor {
	return &bolnaExecutor{client: http.DefaultClient, baseURL: bolnaAPIBaseURL}
}

func (e *bolnaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bolna", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bolna.get_user_info":
		payload, err := e.request(ctx, auth, secret, "/user/me", nil, false)
		if err != nil {
			return nil, err
		}
		user, err := bolnaUser(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	case "bolna.list_agents":
		payload, err := e.request(ctx, auth, secret, "/v2/agent/all", nil, false)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bolna agents response must be an array")
		}
		agents := make([]any, len(items))
		for index, item := range items {
			if agents[index], err = bolnaAgent(item, "agents["+strconv.Itoa(index)+"]"); err != nil {
				return nil, err
			}
		}
		return map[string]any{"agents": agents}, nil
	case "bolna.get_agent":
		agentID, err := providers.ProviderInputString(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/v2/agent/"+providers.JSEncode(agentID), nil, true)
		if err != nil {
			return nil, err
		}
		agent, err := bolnaAgent(payload, "agent")
		if err != nil {
			return nil, err
		}
		return map[string]any{"agent": agent}, nil
	case "bolna.list_agent_executions":
		agentID, err := providers.ProviderInputString(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		query, err := bolnaExecutionQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/v2/agent/"+providers.JSEncode(agentID)+"/executions", query, true)
		if err != nil {
			return nil, err
		}
		record, err := bolnaResponseObject(payload, "Bolna execution list response")
		if err != nil {
			return nil, err
		}
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bolna execution list did not include data")
		}
		pageNumber, err := bolnaRequiredInteger(record["page_number"], "page_number")
		if err != nil {
			return nil, err
		}
		pageSize, err := bolnaRequiredInteger(record["page_size"], "page_size")
		if err != nil {
			return nil, err
		}
		total, err := bolnaRequiredInteger(record["total"], "total")
		if err != nil {
			return nil, err
		}
		hasMore, ok := record["has_more"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bolna response missing has_more")
		}
		executions := make([]any, len(items))
		for index, item := range items {
			if executions[index], err = bolnaExecution(item, "executions["+strconv.Itoa(index)+"]"); err != nil {
				return nil, err
			}
		}
		return map[string]any{
			"page_number": pageNumber,
			"page_size":   pageSize,
			"total":       total,
			"has_more":    hasMore,
			"executions":  executions,
		}, nil
	case "bolna.get_execution":
		executionID, err := providers.ProviderInputString(req.Input, "execution_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/executions/"+providers.JSEncode(executionID), nil, true)
		if err != nil {
			return nil, err
		}
		execution, err := bolnaExecution(payload, "execution")
		if err != nil {
			return nil, err
		}
		return map[string]any{"execution": execution}, nil
	case "bolna.get_execution_raw_logs":
		executionID, err := providers.ProviderInputString(req.Input, "execution_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/executions/"+providers.JSEncode(executionID)+"/log", nil, true)
		if err != nil {
			return nil, err
		}
		record, err := bolnaResponseObject(payload, "Bolna execution log response")
		if err != nil {
			return nil, err
		}
		data, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bolna execution log response did not include data")
		}
		status, err := bolnaRequiredString(record["status"], "status")
		if err != nil {
			return nil, err
		}
		logs := make([]any, len(data))
		for index, item := range data {
			if logs[index], err = bolnaExecutionLog(item, "logs["+strconv.Itoa(index)+"]"); err != nil {
				return nil, err
			}
		}
		return map[string]any{"status": status, "logs": logs}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *bolnaExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values, notFoundAsInvalidInput bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bolna returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		message := bolnaErrorMessage(payload)
		if message == "" {
			message = "Bolna request failed with " + strconv.Itoa(status)
		}
		message = providers.ProviderRedactKey(message, secret)
		if status == http.StatusNotFound && notFoundAsInvalidInput {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func bolnaErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if text := bolnaOptionalString(record[field]); text != nil {
			return *text
		}
	}

	return ""
}

func bolnaExecutionQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for name, key := range map[string]string{
		"status": "status", "call_type": "call_type", "provider": "provider", "batch_id": "batch_id", "from": "from", "to": "to",
	} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(key, value)
		}
	}
	for name, key := range map[string]string{"page_number": "page_number", "page_size": "page_size"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(key, strconv.Itoa(value))
		}
	}
	if value, ok := input["answered_by_voice_mail"].(bool); ok {
		query.Set("answered_by_voice_mail", strconv.FormatBool(value))
	}

	return query, nil
}

func bolnaUser(payload any) (map[string]any, error) {
	record, err := bolnaResponseObject(payload, "Bolna user response")
	if err != nil {
		return nil, err
	}
	id, err := bolnaRequiredString(record["id"], "id")
	if err != nil {
		return nil, err
	}
	user := map[string]any{"id": id}
	if value := bolnaOptionalString(record["name"]); value != nil {
		user["name"] = *value
	}
	if value := bolnaOptionalString(record["email"]); value != nil {
		user["email"] = *value
	}
	if value, ok := record["wallet"].(float64); ok {
		user["wallet"] = value
	}
	if concurrency, err := bolnaConcurrency(record["concurrency"]); err != nil {
		return nil, err
	} else if concurrency != nil {
		user["concurrency"] = concurrency
	}

	return user, nil
}

func bolnaConcurrency(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	maximum, err := bolnaRequiredInteger(record["max"], "concurrency.max")
	if err != nil {
		return nil, err
	}
	current, err := bolnaRequiredInteger(record["current"], "concurrency.current")
	if err != nil {
		return nil, err
	}

	return map[string]any{"max": maximum, "current": current}, nil
}

func bolnaAgent(payload any, context string) (map[string]any, error) {
	record, err := bolnaResponseObject(payload, context+" response")
	if err != nil {
		return nil, err
	}
	id, err := bolnaRequiredString(record["id"], context+".id")
	if err != nil {
		return nil, err
	}
	agentName, err := bolnaRequiredString(record["agent_name"], context+".agent_name")
	if err != nil {
		return nil, err
	}
	createdAt, err := bolnaRequiredString(record["created_at"], context+".created_at")
	if err != nil {
		return nil, err
	}
	agent := map[string]any{"id": id, "agent_name": agentName, "created_at": createdAt}
	if value := bolnaOptionalString(record["agent_type"]); value != nil {
		agent["agent_type"] = *value
	}
	if value := bolnaOptionalString(record["agent_status"]); value != nil {
		agent["agent_status"] = *value
	}
	if value := bolnaOptionalString(record["updated_at"]); value != nil {
		agent["updated_at"] = *value
	}
	if tasks, ok := record["tasks"]; ok {
		values, err := bolnaLooseObjectArray(tasks, context+".tasks")
		if err != nil {
			return nil, err
		}
		agent["tasks"] = values
	}
	if value, ok := record["ingest_source_config"]; ok {
		normalized, err := bolnaNullableLooseObject(value, context+".ingest_source_config")
		if err != nil {
			return nil, err
		}
		agent["ingest_source_config"] = normalized
	}
	if value, ok := record["agent_prompts"]; ok {
		normalized, err := bolnaLooseObject(value, context+".agent_prompts")
		if err != nil {
			return nil, err
		}
		agent["agent_prompts"] = normalized
	}

	return agent, nil
}

func bolnaExecution(payload any, context string) (map[string]any, error) {
	record, err := bolnaResponseObject(payload, context+" response")
	if err != nil {
		return nil, err
	}
	id, err := bolnaRequiredString(record["id"], context+".id")
	if err != nil {
		return nil, err
	}
	agentID, err := bolnaRequiredString(record["agent_id"], context+".agent_id")
	if err != nil {
		return nil, err
	}
	status, err := bolnaRequiredString(record["status"], context+".status")
	if err != nil {
		return nil, err
	}
	createdAt, err := bolnaRequiredString(record["created_at"], context+".created_at")
	if err != nil {
		return nil, err
	}
	execution := map[string]any{"id": id, "agent_id": agentID, "status": status, "created_at": createdAt}
	for key, field := range map[string]string{
		"batch_id": "batch_id", "error_message": "error_message", "transcript": "transcript", "updated_at": "updated_at",
	} {
		if value := bolnaOptionalString(record[field]); value != nil {
			execution[key] = *value
		}
	}
	for key, field := range map[string]string{"conversation_duration": "conversation_duration", "total_cost": "total_cost"} {
		if value, ok := record[field].(float64); ok {
			execution[key] = value
		}
	}
	if value, ok := record["answered_by_voice_mail"].(bool); ok {
		execution["answered_by_voice_mail"] = value
	}
	for _, field := range []string{"cost_breakdown", "telephony_data", "transfer_call_data", "batch_run_details", "context_details"} {
		if value, ok := record[field]; ok {
			normalized, err := bolnaLooseObject(value, context+"."+field)
			if err != nil {
				return nil, err
			}
			execution[field] = normalized
		}
	}
	if value, ok := record["extracted_data"]; ok {
		normalized, err := bolnaNullableLooseObject(value, context+".extracted_data")
		if err != nil {
			return nil, err
		}
		execution["extracted_data"] = normalized
	}

	return execution, nil
}

func bolnaExecutionLog(payload any, context string) (map[string]any, error) {
	record, err := bolnaResponseObject(payload, context+" response")
	if err != nil {
		return nil, err
	}
	createdAt, err := bolnaRequiredString(record["created_at"], context+".created_at")
	if err != nil {
		return nil, err
	}
	logType, err := bolnaRequiredString(record["type"], context+".type")
	if err != nil {
		return nil, err
	}
	component, err := bolnaRequiredString(record["component"], context+".component")
	if err != nil {
		return nil, err
	}
	data, err := bolnaRequiredString(record["data"], context+".data")
	if err != nil {
		return nil, err
	}
	entry := map[string]any{"created_at": createdAt, "type": logType, "component": component, "data": data}
	if value := bolnaOptionalString(record["provider"]); value != nil {
		entry["provider"] = *value
	}
	if value := bolnaOptionalString(record["reasoning_content"]); value != nil {
		entry["reasoning_content"] = *value
	}

	return entry, nil
}

func bolnaLooseObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bolna response missing %s", field)
	}

	return record, nil
}

func bolnaNullableLooseObject(value any, field string) (any, error) {
	if value == nil {
		return nil, nil
	}

	return bolnaLooseObject(value, field)
}

func bolnaLooseObjectArray(value any, field string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bolna response missing %s", field)
	}
	values := make([]any, len(items))
	for index, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bolna response missing %s[%d]", field, index)
		}
		values[index] = item
	}

	return values, nil
}

func bolnaResponseObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", label)
	}

	return record, nil
}

func bolnaRequiredString(value any, field string) (string, error) {
	text := bolnaOptionalString(value)
	if text == nil {
		return "", contract.Errorf(contract.ErrProviderRequest, "Bolna response missing %s", field)
	}

	return *text, nil
}

func bolnaRequiredInteger(value any, field string) (int, error) {
	number, ok := bolnaInteger(value)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Bolna response missing %s", field)
	}

	return number, nil
}

func bolnaInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if number == math.Trunc(number) {
			return int(number), true
		}
	}

	return 0, false
}

func bolnaOptionalString(value any) *string {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	return &text
}

// bolnaProxy forwards caller requests to Bolna with the stored Bearer key.
type bolnaProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewBolnaProxy() *bolnaProxy {
	return &bolnaProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Authorization", "Bearer " + apiKey },
		},
		baseURL: bolnaAPIBaseURL,
	}
}

func (p *bolnaProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bolna", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Bolna Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
