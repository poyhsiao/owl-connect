package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	aLeadsBaseURL       = "https://api.a-leads.co/gateway/v1"
	aLeadsSearchBaseURL = aLeadsBaseURL + "/search"
)

// aLeadsExecutor implements the A-Leads email, personal email, phone and
// verification lookups.
type aLeadsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewALeadsExecutor() *aLeadsExecutor {
	return &aLeadsExecutor{client: http.DefaultClient, baseURL: aLeadsSearchBaseURL}
}

func (e *aLeadsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	switch req.ActionID {
	case "a_leads.find_email":
		path = "/find-email"
	case "a_leads.find_personal_email":
		path = "/find-email/personal"
	case "a_leads.find_phone":
		path = "/find-phone"
	case "a_leads.verify_email":
		path = "/verify-email"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "A-Leads", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	body, err := aLeadsDataBody(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, path, body)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "a_leads.find_email":
		return map[string]any{
			"message":  aLeadsMessage(payload),
			"response": aLeadsNestedRecord(payload, "data", "response"),
			"raw":      payload,
		}, nil
	case "a_leads.find_personal_email":
		return map[string]any{
			"message":        aLeadsMessage(payload),
			"personal_email": aLeadsNestedString(payload, "data", "personal_email"),
			"raw":            payload,
		}, nil
	case "a_leads.find_phone":
		return map[string]any{
			"message":      aLeadsMessage(payload),
			"phone_number": aLeadsNestedString(payload, "data", "response", "phone_number"),
			"raw":          payload,
		}, nil
	default:
		return map[string]any{
			"message":  aLeadsMessage(payload),
			"response": aLeadsNestedRecord(payload, "data", "response"),
			"raw":      payload,
		}, nil
	}
}

func (e *aLeadsExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, body map[string]any) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload, err := aLeadsJSONObject(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, aLeadsError(status, providers.ProviderRedactKey(aLeadsErrorMessage(payload, status), auth.HeaderValue))
	}

	return payload, nil
}

// aLeadsDataBody validates the action's required fields and wraps the trimmed
// input in the {"data": {...}} envelope A-Leads expects.
func aLeadsDataBody(actionID string, input map[string]any) (map[string]any, error) {
	if actionID == "a_leads.find_email" {
		_, hasDocument := aLeadsTrimmedString(input["document_id"])
		firstName, hasFirst := aLeadsTrimmedString(input["first_name"])
		lastName, hasLast := aLeadsTrimmedString(input["last_name"])
		website, hasWebsite := aLeadsTrimmedString(input["website"])
		if !hasDocument && !(hasFirst && firstName != "" && hasLast && lastName != "" && hasWebsite && website != "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "document_id or first_name, last_name and website are required.")
		}
	}
	if actionID == "a_leads.find_personal_email" || actionID == "a_leads.find_phone" {
		if _, err := providers.ProviderInputString(input, "linkedin_username"); err != nil {
			return nil, err
		}
	}
	if actionID == "a_leads.verify_email" {
		if _, err := providers.ProviderInputString(input, "email"); err != nil {
			return nil, err
		}
	}

	data := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok {
			data[key] = strings.TrimSpace(text)
			continue
		}
		data[key] = value
	}

	return map[string]any{"data": data}, nil
}

func aLeadsTrimmedString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}

	return strings.TrimSpace(text), true
}

func aLeadsJSONObject(raw []byte) (map[string]any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "A-Leads returned invalid JSON")
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "A-Leads returned a non-object response")
	}

	return object, nil
}

func aLeadsMessage(payload map[string]any) map[string]any {
	if message, ok := payload["message"].(map[string]any); ok {
		return message
	}

	return map[string]any{}
}

func aLeadsNestedRecord(payload map[string]any, keys ...string) map[string]any {
	var current any = payload
	for _, key := range keys {
		object, ok := current.(map[string]any)
		if !ok {
			return map[string]any{}
		}
		current = object[key]
	}
	if record, ok := current.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func aLeadsNestedString(payload map[string]any, keys ...string) any {
	var current any = payload
	for _, key := range keys {
		object, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = object[key]
	}
	if text, ok := current.(string); ok {
		return text
	}

	return nil
}

func aLeadsErrorMessage(payload map[string]any, status int) string {
	if message, ok := payload["message"].(map[string]any); ok {
		if text, ok := message["description"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	if text, ok := payload["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if text, ok := payload["error"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return "A-Leads request failed with HTTP " + http.StatusText(status)
}

func aLeadsError(status int, message string) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status >= 400 && status < 500:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}
