package devtools

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cursorDefaultBaseURL = "https://api.cursor.com"

type cursorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCursorExecutor() *cursorExecutor {
	return &cursorExecutor{client: http.DefaultClient, baseURL: cursorDefaultBaseURL}
}

func (e *cursorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method := http.MethodGet
	path := ""
	query := url.Values{}
	body := map[string]any{}
	switch req.ActionID {
	case "cursor.create_agent":
		method, path = http.MethodPost, "/v1/agents"
		if err := cursorValidatePrompt(req.Input); err != nil {
			return nil, err
		}
		if err := cursorValidateMode(req.Input); err != nil {
			return nil, err
		}
		body = req.Input
	case "cursor.list_agents":
		path = "/v1/agents"
		if err := cursorQueryNumber(query, req.Input, "limit", 1, 100); err != nil {
			return nil, err
		}
		cursorQueryString(query, req.Input, "cursor", "prUrl")
		if value, ok := req.Input["includeArchived"].(bool); ok {
			query.Set("includeArchived", strconv.FormatBool(value))
		}
	case "cursor.get_agent", "cursor.delete_agent", "cursor.archive_agent", "cursor.unarchive_agent":
		agentID, err := cursorSegment(req.Input, "agentId")
		if err != nil {
			return nil, err
		}
		path = "/v1/agents/" + providers.JSEncode(agentID)
		switch req.ActionID {
		case "cursor.delete_agent":
			method = http.MethodDelete
		case "cursor.archive_agent":
			method, path = http.MethodPost, path+"/archive"
		case "cursor.unarchive_agent":
			method, path = http.MethodPost, path+"/unarchive"
		}
	case "cursor.create_run":
		agentID, err := cursorSegment(req.Input, "agentId")
		if err != nil {
			return nil, err
		}
		if err := cursorValidatePrompt(req.Input); err != nil {
			return nil, err
		}
		if err := cursorValidateMode(req.Input); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/agents/"+providers.JSEncode(agentID)+"/runs"
		for _, key := range []string{"prompt", "mode", "mcpServers"} {
			if value, ok := req.Input[key]; ok && value != nil {
				body[key] = value
			}
		}
	case "cursor.list_runs":
		agentID, err := cursorSegment(req.Input, "agentId")
		if err != nil {
			return nil, err
		}
		path = "/v1/agents/" + providers.JSEncode(agentID) + "/runs"
		if err := cursorQueryNumber(query, req.Input, "limit", 1, 100); err != nil {
			return nil, err
		}
		cursorQueryString(query, req.Input, "cursor")
	case "cursor.get_run", "cursor.cancel_run":
		agentID, err := cursorSegment(req.Input, "agentId")
		if err != nil {
			return nil, err
		}
		runID, err := cursorSegment(req.Input, "runId")
		if err != nil {
			return nil, err
		}
		path = "/v1/agents/" + providers.JSEncode(agentID) + "/runs/" + providers.JSEncode(runID)
		if req.ActionID == "cursor.cancel_run" {
			method, path = http.MethodPost, path+"/cancel"
		}
	case "cursor.list_models":
		path = "/v1/models"
	case "cursor.list_team_members":
		path = "/teams/members"
	case "cursor.list_audit_logs":
		path = "/teams/audit-logs"
		cursorQueryString(query, req.Input, "startTime", "endTime", "search")
		if err := cursorQueryList(query, req.Input, "eventTypes"); err != nil {
			return nil, err
		}
		if err := cursorQueryList(query, req.Input, "users"); err != nil {
			return nil, err
		}
		if err := cursorQueryNumber(query, req.Input, "page", 1, 0); err != nil {
			return nil, err
		}
		if err := cursorQueryNumber(query, req.Input, "pageSize", 1, 500); err != nil {
			return nil, err
		}
	case "cursor.get_daily_usage_data":
		method, path = http.MethodPost, "/teams/daily-usage-data"
		if err := cursorRequireInt(req.Input, "startDate"); err != nil {
			return nil, err
		}
		if err := cursorRequireInt(req.Input, "endDate"); err != nil {
			return nil, err
		}
		if err := cursorQueryNumber(query, req.Input, "page", 1, 0); err != nil {
			return nil, err
		}
		if err := cursorQueryNumber(query, req.Input, "pageSize", 1, 1000); err != nil {
			return nil, err
		}
		body = req.Input
	case "cursor.get_team_spend":
		method, path = http.MethodPost, "/teams/spend"
		if value, ok := req.Input["sortBy"]; ok && value != nil {
			if !cursorOneOf(providers.ProviderStringValue(value), "amount", "date", "user") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sortBy must be amount, date or user.")
			}
		}
		if value, ok := req.Input["sortDirection"]; ok && value != nil {
			if !cursorOneOf(providers.ProviderStringValue(value), "asc", "desc") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sortDirection must be asc or desc.")
			}
		}
		if err := cursorQueryNumber(query, req.Input, "page", 1, 0); err != nil {
			return nil, err
		}
		if err := cursorQueryNumber(query, req.Input, "pageSize", 1, 0); err != nil {
			return nil, err
		}
		body = req.Input
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cursor", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(e.baseURL, "/") + path + cursorQuerySuffix(query),
		Headers: map[string]string{
			"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(secret+":")),
		},
	}
	if len(body) > 0 {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cursor returned invalid JSON")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cursor response must be an object")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(cursorErrorMessage(record, status), secret))
	}

	switch req.ActionID {
	case "cursor.list_team_members":
		items, ok := record["teamMembers"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cursor teamMembers must be an array")
		}
		return map[string]any{"teamMembers": items, "raw": record}, nil
	case "cursor.list_audit_logs":
		events, ok := record["events"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cursor events must be an array")
		}
		pagination, ok := record["pagination"].(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cursor pagination must be an object")
		}
		result := map[string]any{"events": events, "pagination": pagination, "raw": record}
		if params, ok := record["params"]; ok {
			result["params"] = params
		}
		return result, nil
	case "cursor.get_daily_usage_data":
		data, ok := record["data"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cursor daily usage data must be an array")
		}
		period, ok := record["period"].(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cursor period must be an object")
		}
		result := map[string]any{"data": data, "period": period, "raw": record}
		if pagination, ok := record["pagination"]; ok {
			result["pagination"] = pagination
		}
		return result, nil
	case "cursor.get_team_spend":
		items, ok := record["teamMemberSpend"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cursor teamMemberSpend must be an array")
		}
		result := map[string]any{"teamMemberSpend": items, "raw": record}
		for _, key := range []string{"subscriptionCycleStart", "totalMembers", "totalPages"} {
			value, ok, err := providers.ProviderOptionalInt(record, key)
			if err != nil || !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Cursor "+key+" is invalid")
			}
			result[key] = float64(value)
		}
		return result, nil
	default:
		return record, nil
	}
}

func cursorSegment(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s cannot be a dot segment.", name)
	}
	return value, nil
}

func cursorValidatePrompt(input map[string]any) error {
	prompt, ok := input["prompt"].(map[string]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "prompt must be an object with text.")
	}
	text, ok := prompt["text"].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "prompt.text must be a non-empty string.")
	}
	return nil
}

func cursorValidateMode(input map[string]any) error {
	if value, ok := input["mode"]; ok && value != nil {
		if !cursorOneOf(providers.ProviderStringValue(value), "agent", "plan") {
			return contract.Errorf(contract.ErrInvalidInput, "mode must be agent or plan.")
		}
	}
	return nil
}

func cursorRequireInt(input map[string]any, name string) error {
	_, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
	}
	return nil
}

func cursorQueryString(query url.Values, input map[string]any, fields ...string) {
	for _, field := range fields {
		if text, ok := input[field].(string); ok && strings.TrimSpace(text) != "" {
			query.Set(field, text)
		}
	}
}

func cursorQueryNumber(query url.Values, input map[string]any, field string, minValue, maxValue int) error {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if value < minValue || (maxValue > 0 && value > maxValue) {
		return contract.Errorf(contract.ErrInvalidInput, "%s is out of range.", field)
	}
	query.Set(field, strconv.Itoa(value))
	return nil
}

func cursorQueryList(query url.Values, input map[string]any, field string) error {
	items, ok := input[field].([]any)
	if !ok {
		return nil
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", field)
		}
		values = append(values, text)
	}
	if len(values) > 0 {
		query.Set(field, strings.Join(values, ","))
	}
	return nil
}

func cursorQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func cursorOneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func cursorErrorMessage(record map[string]any, status int) string {
	if errorRecord, ok := record["error"].(map[string]any); ok {
		if message, ok := errorRecord["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	for _, key := range []string{"message", "error", "code"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	return fmt.Sprintf("Cursor request failed with HTTP %d", status)
}
