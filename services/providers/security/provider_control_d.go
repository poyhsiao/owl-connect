package security

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const controlDAPIBaseURL = "https://api.controld.com"

type controlDExecutor struct {
	client  *http.Client
	baseURL string
}

func NewControlDExecutor() *controlDExecutor {
	return &controlDExecutor{client: http.DefaultClient, baseURL: controlDAPIBaseURL}
}

func (e *controlDExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "control_d.get_current_ip", "control_d.list_profiles", "control_d.get_profile",
		"control_d.list_service_categories", "control_d.list_services_by_category",
		"control_d.list_profile_rules", "control_d.upsert_profile_rule", "control_d.delete_profile_rule":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Control D", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var path, method string
	var body map[string]any
	switch req.ActionID {
	case "control_d.get_current_ip":
		path = "/ip"
	case "control_d.list_profiles":
		path = "/profiles"
	case "control_d.get_profile":
		id, err := providers.ProviderInputString(req.Input, "profileId")
		if err != nil {
			return nil, err
		}
		path = "/profiles/" + providers.JSEncode(id)
	case "control_d.list_service_categories":
		path = "/services/categories"
	case "control_d.list_services_by_category":
		category, err := providers.ProviderInputString(req.Input, "category")
		if err != nil {
			return nil, err
		}
		path = "/services/categories/" + providers.JSEncode(category)
	case "control_d.list_profile_rules":
		id, err := providers.ProviderInputString(req.Input, "profileId")
		if err != nil {
			return nil, err
		}
		path = "/profiles/" + providers.JSEncode(id) + "/rules"
	case "control_d.upsert_profile_rule":
		id, err := providers.ProviderInputString(req.Input, "profileId")
		if err != nil {
			return nil, err
		}
		hostnames, ok := req.Input["hostnames"].([]any)
		if !ok || len(hostnames) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "hostnames must be a non-empty array.")
		}
		do, _, err := providers.ProviderOptionalInt(req.Input, "do")
		if err != nil {
			return nil, err
		}
		via := providers.ProviderOptionalString(req.Input, "via")
		if (do == 2 || do == 3) && via == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "via is required when do is 2 or 3.")
		}
		method = http.MethodPut
		path = "/profiles/" + providers.JSEncode(id) + "/rules"
		body = map[string]any{"hostnames": hostnames, "status": 1}
		if _, exists := req.Input["do"]; exists {
			body["do"] = req.Input["do"]
		}
		if _, exists := req.Input["status"]; exists {
			body["status"] = req.Input["status"]
		}
		if via != "" {
			body["via"] = via
		}
		if viaV6 := providers.ProviderOptionalString(req.Input, "viaV6"); viaV6 != "" {
			body["via_v6"] = viaV6
		}
	case "control_d.delete_profile_rule":
		id, err := providers.ProviderInputString(req.Input, "profileId")
		if err != nil {
			return nil, err
		}
		ruleID, err := providers.ProviderInputString(req.Input, "ruleId")
		if err != nil {
			return nil, err
		}
		method = http.MethodDelete
		path = "/profiles/" + providers.JSEncode(id) + "/rules/" + providers.JSEncode(ruleID)
	}
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if forceOrgID := providers.ProviderOptionalString(req.Input, "forceOrgId"); forceOrgID != "" {
		headers["X-Force-Org-Id"] = forceOrgID
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := controlDDecode(raw)
	if status < 200 || status >= 300 || payload["success"] == false {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	responseBody, _ := payload["body"].(map[string]any)
	if responseBody == nil && req.ActionID != "control_d.upsert_profile_rule" && req.ActionID != "control_d.delete_profile_rule" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Control D response missing object body.")
	}

	switch req.ActionID {
	case "control_d.get_current_ip":
		if responseBody == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Control D response missing object body.")
		}
		out := map[string]any{}
		for _, key := range []string{"ip", "type", "org", "country", "handler"} {
			value, ok := responseBody[key].(string)
			if !ok || strings.TrimSpace(value) == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Control D current ip %s is missing.", key)
			}
			out[key] = value
		}
		return out, nil
	case "control_d.list_profiles":
		return map[string]any{"profiles": controlDArray(responseBody["profiles"], "Control D profiles")}, nil
	case "control_d.get_profile":
		return map[string]any{"profile": responseBody}, nil
	case "control_d.list_service_categories":
		return map[string]any{"categories": controlDArray(responseBody["categories"], "Control D categories")}, nil
	case "control_d.list_services_by_category":
		return map[string]any{"services": controlDArray(responseBody["services"], "Control D services")}, nil
	case "control_d.list_profile_rules":
		return map[string]any{"rules": controlDArray(responseBody["rules"], "Control D rules")}, nil
	case "control_d.upsert_profile_rule":
		ruleRaw, ruleStatus, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     strings.TrimRight(e.baseURL, "/") + "/profiles/" + providers.JSEncode(providers.ProviderOptionalString(req.Input, "profileId")) + "/rules",
			Headers: headers,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		ruleRecord, ruleMessage := controlDDecode(ruleRaw)
		if ruleStatus < 200 || ruleStatus >= 300 || ruleRecord["success"] == false {
			return nil, providers.ProviderStatusError(ruleStatus, providers.ProviderRedactKey(ruleMessage, secret))
		}
		ruleBody, ok := ruleRecord["body"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Control D response missing object body.")
		}
		rules := controlDArray(ruleBody["rules"], "Control D rules")
		requested := map[string]bool{}
		for _, value := range body["hostnames"].([]any) {
			requested[providers.ProviderStringValue(value)] = true
		}
		matched := make([]any, 0, len(rules))
		seen := map[string]bool{}
		for _, item := range rules {
			rule, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Control D rule must be an object.")
			}
			key := providers.ProviderStringValue(rule["PK"])
			if requested[key] && !seen[key] {
				seen[key] = true
				matched = append(matched, rule)
			}
		}
		if len(matched) != len(requested) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Control D could not confirm all upserted rules.")
		}
		return map[string]any{"rules": matched}, nil
	case "control_d.delete_profile_rule":
		out := map[string]any{
			"deleted":   true,
			"profileId": providers.ProviderOptionalString(req.Input, "profileId"),
			"ruleId":    providers.ProviderOptionalString(req.Input, "ruleId"),
		}
		if message, ok := payload["message"].(string); ok {
			out["message"] = message
		}
		return out, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func controlDArray(value any, label string) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return []any{}
		}
	}
	return items
}

func controlDDecode(raw []byte) (map[string]any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return map[string]any{}, strings.TrimSpace(string(raw))
	}
	record, ok := value.(map[string]any)
	if !ok {
		if text, ok := value.(string); ok {
			return map[string]any{}, strings.TrimSpace(text)
		}
		return map[string]any{}, ""
	}
	if errorObj, ok := record["error"].(map[string]any); ok {
		if text, ok := errorObj["message"].(string); ok && strings.TrimSpace(text) != "" {
			return record, strings.TrimSpace(text)
		}
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return record, strings.TrimSpace(text)
		}
	}
	return record, ""
}
