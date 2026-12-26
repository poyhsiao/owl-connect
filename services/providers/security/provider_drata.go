package security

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

var drataRegionBaseURLs = map[string]string{
	"us":   "https://public-api.drata.com/public/v2",
	"eu":   "https://public-api.eu.drata.com/public/v2",
	"apac": "https://public-api.apac.drata.com/public/v2",
}

// DrataExecutor implements Drata company, workspace, personnel, control and
// vendor read actions.
type DrataExecutor struct {
	Client   *http.Client
	BaseURLs map[string]string
}

func NewDrataExecutor() *DrataExecutor { return &DrataExecutor{} }

func (e *DrataExecutor) baseURL(region string) string {
	if e.BaseURLs != nil {
		if base, ok := e.BaseURLs[region]; ok {
			return base
		}
	}

	return drataRegionBaseURLs[region]
}

func (e *DrataExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DrataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "drata.get_company", "drata.list_workspaces", "drata.list_personnel", "drata.get_personnel",
		"drata.list_controls", "drata.get_control", "drata.list_vendors", "drata.get_vendor":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential struct {
		APIKey string `json:"apiKey"`
		Region string `json:"region"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Drata Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Drata Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Drata Connection credential needs an apiKey.")
	}
	region := strings.ToLower(strings.TrimSpace(credential.Region))
	if region == "" {
		region = "us"
	}
	baseURL := e.baseURL(region)
	if baseURL == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Drata Connection region must be us, eu, or apac.")
	}
	headers := map[string]string{"Authorization": "Bearer " + apiKey}
	if err := drataValidateInputTypes(req.Input); err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "drata.get_company":
		payload, err := e.request(ctx, headers, apiKey, baseURL+"/company", nil)
		if err != nil {
			return nil, err
		}
		record, err := drataObject(payload, "Drata company response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"company": record, "raw": record}, nil
	case "drata.list_workspaces":
		return drataList(ctx, e, headers, apiKey, baseURL+"/workspaces", nil, req.Input, nil)
	case "drata.list_personnel":
		extra := map[string][]string{
			"employmentStatus[]": drataStringSlice(req.Input, "employmentStatus"),
			"complianceStatus[]": drataStringSlice(req.Input, "complianceStatus"),
		}
		return drataList(ctx, e, headers, apiKey, baseURL+"/personnel", nil, req.Input, extra)
	case "drata.get_personnel":
		id, err := drataPathIdentifier(req.Input, "personnelId")
		if err != nil {
			return nil, err
		}
		return drataGet(ctx, e, headers, apiKey, baseURL+"/personnel/"+providers.JSEncode(id), req.Input, "personnel")
	case "drata.list_controls":
		workspaceID, err := drataIntegerString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		extra := map[string][]string{
			"isMonitored":    drataBoolString(req.Input, "isMonitored"),
			"isReady":        drataBoolString(req.Input, "isReady"),
			"hasEvidence":    drataBoolString(req.Input, "hasEvidence"),
			"hasPolicy":      drataBoolString(req.Input, "hasPolicy"),
			"hasPassingTest": drataBoolString(req.Input, "hasPassingTest"),
			"ticketStatus":   drataSingleString(req.Input, "ticketStatus"),
			"policyId":       drataIntegerStringSlice(req.Input, "policyId"),
			"isEnabled":      drataBoolString(req.Input, "isEnabled"),
			"isArchived":     drataBoolString(req.Input, "isArchived"),
		}
		return drataList(ctx, e, headers, apiKey, baseURL+"/workspaces/"+workspaceID+"/controls", nil, req.Input, extra)
	case "drata.get_control":
		workspaceID, err := drataIntegerString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		controlID, err := drataPathIdentifier(req.Input, "controlId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		drataSetQuery(query, "cursor", drataSingleString(req.Input, "cursor"))
		drataSetQuery(query, "size", drataIntegerStringSlice(req.Input, "size"))
		drataSetQuery(query, "sort", drataSingleString(req.Input, "sort"))
		drataSetQuery(query, "sortDir", drataSingleString(req.Input, "sortDir"))
		return drataGet(ctx, e, headers, apiKey, baseURL+"/workspaces/"+workspaceID+"/controls/"+providers.JSEncode(controlID), req.Input, "control", query)
	case "drata.list_vendors":
		extra := map[string][]string{
			"category":            drataSingleString(req.Input, "category"),
			"impactLevel":         drataSingleString(req.Input, "impactLevel"),
			"renewalDate":         drataSingleString(req.Input, "renewalDate"),
			"renewalScheduleType": drataSingleString(req.Input, "renewalScheduleType"),
			"risk":                drataSingleString(req.Input, "risk"),
			"status":              drataSingleString(req.Input, "status"),
			"type":                drataSingleString(req.Input, "type"),
		}
		return drataList(ctx, e, headers, apiKey, baseURL+"/vendors", nil, req.Input, extra)
	default:
		vendorID, err := drataIntegerString(req.Input, "vendorId")
		if err != nil {
			return nil, err
		}
		return drataGet(ctx, e, headers, apiKey, baseURL+"/vendors/"+vendorID, req.Input, "vendor")
	}
}

func (e *DrataExecutor) request(ctx context.Context, headers map[string]string, secret, endpoint string, query url.Values) (any, error) {
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := drataErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Drata API request failed with status %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func drataList(ctx context.Context, e *DrataExecutor, headers map[string]string, secret, endpoint string, _ url.Values, input map[string]any, extra map[string][]string) (map[string]any, error) {
	query := drataCommonQuery(input)
	for key, values := range extra {
		drataSetQuery(query, key, values)
	}
	payload, err := e.request(ctx, headers, secret, endpoint, query)
	if err != nil {
		return nil, err
	}
	record, err := drataObject(payload, "Drata list response")
	if err != nil {
		return nil, err
	}
	items, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Drata data must be an array")
	}
	pagination := record["pagination"]
	if pagination == nil {
		pagination = map[string]any{}
	}

	return map[string]any{"data": items, "pagination": pagination, "raw": record}, nil
}

func drataGet(ctx context.Context, e *DrataExecutor, headers map[string]string, secret, endpoint string, input map[string]any, key string, extra ...url.Values) (map[string]any, error) {
	query := url.Values{}
	if len(extra) > 0 {
		query = extra[0]
	}
	drataSetQuery(query, "expand[]", drataStringSlice(input, "expand"))
	payload, err := e.request(ctx, headers, secret, endpoint, query)
	if err != nil {
		return nil, err
	}
	record, err := drataObject(payload, "Drata "+key+" response")
	if err != nil {
		return nil, err
	}

	return map[string]any{key: record, "raw": record}, nil
}

func drataValidateInputTypes(input map[string]any) error {
	for _, name := range []string{"size", "policyId"} {
		if _, _, err := providers.ProviderOptionalInt(input, name); err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}
	}
	for _, name := range []string{"cursor", "sort", "sortDir", "ticketStatus", "category", "impactLevel", "renewalDate", "renewalScheduleType", "risk", "status", "type"} {
		if value, exists := input[name]; exists && value != nil {
			if _, ok := value.(string); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", name)
			}
		}
	}
	for _, name := range []string{"isMonitored", "isReady", "hasEvidence", "hasPolicy", "hasPassingTest", "isEnabled", "isArchived", "includeTotalCount"} {
		if value, exists := input[name]; exists && value != nil {
			if _, ok := value.(bool); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
			}
		}
	}

	return nil
}

func drataCommonQuery(input map[string]any) url.Values {
	query := url.Values{}
	drataSetQuery(query, "cursor", drataSingleString(input, "cursor"))
	drataSetQuery(query, "size", drataIntegerStringSlice(input, "size"))
	drataSetQuery(query, "sort", drataSingleString(input, "sort"))
	drataSetQuery(query, "sortDir", drataSingleString(input, "sortDir"))
	drataSetQuery(query, "includeTotalCount", drataBoolString(input, "includeTotalCount"))
	drataSetQuery(query, "expand[]", drataStringSlice(input, "expand"))

	return query
}

func drataSetQuery(query url.Values, key string, values []string) {
	for _, value := range values {
		query.Add(key, value)
	}
}

func drataSingleString(input map[string]any, key string) []string {
	text := providers.ProviderOptionalString(input, key)
	if text == "" {
		return nil
	}

	return []string{text}
}

func drataStringSlice(input map[string]any, key string) []string {
	items, ok := input[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}

	return out
}

func drataBoolString(input map[string]any, key string) []string {
	value, ok := input[key].(bool)
	if !ok {
		return nil
	}

	return []string{strconv.FormatBool(value)}
}

func drataIntegerString(input map[string]any, key string) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
	}

	return strconv.Itoa(value), nil
}

func drataIntegerStringSlice(input map[string]any, key string) []string {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok {
		return nil
	}

	return []string{strconv.Itoa(value)}
}

func drataPathIdentifier(input map[string]any, key string) (string, error) {
	if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
		return strconv.Itoa(value), nil
	}
	if text := providers.ProviderOptionalString(input, key); text != "" {
		return text, nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an integer or non-empty string.", key)
}

func drataErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func drataObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object", label)
	}

	return record, nil
}
