package marketing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const laGrowthMachineAPIBaseURL = "https://apiv2.lagrowthmachine.com/flow"

// laGrowthMachineExecutor implements the La Growth Machine audience, lead and member actions.
type laGrowthMachineExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLaGrowthMachineExecutor() *laGrowthMachineExecutor {
	return &laGrowthMachineExecutor{client: http.DefaultClient, baseURL: laGrowthMachineAPIBaseURL}
}

func (e *laGrowthMachineExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "La Growth Machine", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "la_growth_machine.list_members":
		path = "/members"
	case "la_growth_machine.list_audiences":
		path = "/audiences"
	case "la_growth_machine.create_audience":
		name, ok := input["name"].(string)
		if !ok || strings.TrimSpace(name) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "name is required.")
		}
		method, path, body = http.MethodPost, "/audiences/create", map[string]any{"name": name}
	case "la_growth_machine.get_audience_detail":
		var id string
		id, err = providers.ProviderInputString(input, "audienceId")
		path = "/audiences/" + providers.JSEncode(id) + "/detail"
	case "la_growth_machine.get_audience_leads":
		var id string
		id, err = providers.ProviderInputString(input, "audienceId")
		path = "/audiences/" + providers.JSEncode(id) + "/leads"
		laGrowthMachineQuery(query, input, []string{"skip", "limit"})
	case "la_growth_machine.search_leads":
		if !laGrowthMachineHasSearchCriteria(input) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one lead search criterion is required.")
		}
		path = "/leads/search"
		laGrowthMachineQuery(query, input, nil)
	case "la_growth_machine.create_or_update_lead":
		if !laGrowthMachineHasLeadIdentifier(input) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one lead identifier is required.")
		}
		method, path, body = http.MethodPost, "/leads", laGrowthMachineCompact(input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}
	if method == "" {
		method = http.MethodGet
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, laGrowthMachineError(raw, status, secret)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch req.ActionID {
	case "la_growth_machine.list_members":
		return map[string]any{"members": laGrowthMachineArray(payload, "members", "data"), "raw": payload}, nil
	case "la_growth_machine.list_audiences":
		record := laGrowthMachineObject(payload)
		return map[string]any{"audiences": laGrowthMachineArray(record, "audiences"), "raw": record}, nil
	case "la_growth_machine.get_audience_leads":
		record := laGrowthMachineObject(payload)
		return map[string]any{
			"leads": laGrowthMachineArray(record, "data"),
			"total": laGrowthMachineNullableInt(record["total"]),
			"raw":   record,
		}, nil
	case "la_growth_machine.search_leads":
		record := laGrowthMachineObject(payload)
		return map[string]any{
			"leads":          laGrowthMachineArray(payload, "data", "leads"),
			"tooManyResults": record["tooManyResults"] == true,
			"raw":            payload,
		}, nil
	default:
		return map[string]any{
			laGrowthMachineResultKey(req.ActionID): laGrowthMachineUnwrap(payload),
			"raw":                                  laGrowthMachineObject(payload),
		}, nil
	}
}

func laGrowthMachineResultKey(action string) string {
	switch action {
	case "la_growth_machine.create_audience", "la_growth_machine.get_audience_detail":
		return "audience"
	default:
		return "lead"
	}
}

func laGrowthMachineError(raw []byte, status int, secret string) error {
	message := laGrowthMachineMessage(raw)
	if message == "" {
		message = fmt.Sprintf("La Growth Machine request failed with HTTP %d.", status)
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}

func laGrowthMachineMessage(raw []byte) string {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	object, ok := value.(map[string]any)
	if !ok {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
		return ""
	}
	switch errValue := object["error"].(type) {
	case string:
		if strings.TrimSpace(errValue) != "" {
			return strings.TrimSpace(errValue)
		}
	case map[string]any:
		for _, key := range []string{"message", "error"} {
			if text, ok := errValue[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	for _, key := range []string{"message", "error_description", "detail"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func laGrowthMachineObject(value any) map[string]any {
	if object, ok := value.(map[string]any); ok {
		return object
	}
	return map[string]any{}
}

func laGrowthMachineArray(value any, keys ...string) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	object := laGrowthMachineObject(value)
	for _, key := range keys {
		if items, ok := object[key].([]any); ok {
			return items
		}
	}
	return []any{}
}

func laGrowthMachineUnwrap(value any) any {
	object := laGrowthMachineObject(value)
	if data, ok := object["data"]; ok {
		return data
	}
	return object
}

func laGrowthMachineNullableInt(value any) any {
	switch number := value.(type) {
	case float64:
		return number
	case int:
		return number
	default:
		return nil
	}
}

func laGrowthMachineQuery(query url.Values, input map[string]any, fields []string) {
	if fields == nil {
		for key, value := range input {
			laGrowthMachineAddQuery(query, key, value)
		}
		return
	}
	for _, key := range fields {
		laGrowthMachineAddQuery(query, key, input[key])
	}
}

func laGrowthMachineAddQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(key, typed)
		}
	case float64, int, bool:
		query.Set(key, providers.ProviderStringValue(typed))
	}
}

func laGrowthMachineCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func laGrowthMachineHasSearchCriteria(input map[string]any) bool {
	for _, value := range input {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return true
		}
	}
	return false
}

func laGrowthMachineHasLeadIdentifier(input map[string]any) bool {
	for _, key := range []string{"leadId", "proEmail", "persoEmail", "linkedinUrl", "twitter"} {
		if laGrowthMachineNonEmptyString(input[key]) {
			return true
		}
	}
	return laGrowthMachineNonEmptyString(input["firstname"]) &&
		laGrowthMachineNonEmptyString(input["lastname"]) &&
		(laGrowthMachineNonEmptyString(input["companyName"]) || laGrowthMachineNonEmptyString(input["companyUrl"]))
}

func laGrowthMachineNonEmptyString(value any) bool {
	text, ok := value.(string)
	return ok && strings.TrimSpace(text) != ""
}
