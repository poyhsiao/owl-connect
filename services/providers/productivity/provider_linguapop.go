package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	linguapopBaseURL             = "https://app.linguapop.eu"
	linguapopLanguagesPath       = "/api/actions/getLanguages"
	linguapopSendInvitationPath  = "/api/actions/sendInvitation"
	linguapopInvitationURLFormat = "Linguapop invitation response field %s must be a string."
)

// LinguapopExecutor implements Linguapop placement test actions. The API key
// travels in the JSON body of sendInvitation; list_available_languages only
// needs the credential to be present.
type LinguapopExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewLinguapopExecutor() *LinguapopExecutor {
	return &LinguapopExecutor{}
}

func (e *LinguapopExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return linguapopBaseURL
}

func (e *LinguapopExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *LinguapopExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "linguapop.list_available_languages":
		return e.listAvailableLanguages(ctx, req)
	case "linguapop.send_invitation":
		return e.sendInvitation(ctx, req)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *LinguapopExecutor) listAvailableLanguages(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if _, err := providers.ResolveAPIKey(req.Credentials, "Linguapop", providers.APIKeyJSONBody("apiKey")); err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL() + linguapopLanguagesPath,
	})
	if err != nil {
		return nil, err
	}

	payload, err := linguapopPayload(raw, status)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, linguapopErrorMessage(payload, status))
	}

	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Linguapop languages response must be an array.")
	}
	languages := make([]map[string]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Linguapop language at index %d must be an object.", index)
		}
		name := linguapopString(record["name"])
		code := linguapopString(record["code"])
		if name == "" || code == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Linguapop language at index %d needs a name and code.", index)
		}
		languages = append(languages, map[string]any{"name": name, "code": code})
	}

	return map[string]any{"languages": languages}, nil
}

func (e *LinguapopExecutor) sendInvitation(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Linguapop", providers.APIKeyJSONBody("apiKey"))
	if err != nil {
		return nil, err
	}

	email, err := providers.ProviderInputString(req.Input, "email")
	if err != nil {
		return nil, err
	}
	languageCode, err := providers.ProviderInputString(req.Input, "languageCode")
	if err != nil {
		return nil, err
	}
	sendEmail, err := linguapopRequiredBool(req.Input, "sendEmail")
	if err != nil {
		return nil, err
	}

	body := map[string]any{
		auth.BodyName:  auth.BodyValue,
		"email":        email,
		"languageCode": languageCode,
		"sendEmail":    sendEmail,
	}
	for _, name := range []string{"externalIdentifier", "name", "callbackUrl", "returnUrl"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, name)); value != "" {
			body[name] = value
		}
	}
	for _, name := range []string{"generateKioskCode", "testReading", "testListening"} {
		value, present, err := linguapopOptionalBool(req.Input, name)
		if err != nil {
			return nil, err
		}
		if present {
			body[name] = value
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL() + linguapopSendInvitationPath,
		Body:   body,
	})
	if err != nil {
		return nil, err
	}

	payload, err := linguapopPayload(raw, status)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, linguapopErrorMessage(payload, status))
	}

	return linguapopNormalizeInvitation(payload)
}

func linguapopPayload(raw []byte, status int) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Linguapop returned malformed JSON.")
		}

		return map[string]any{"message": text}, nil
	}

	return payload, nil
}

func linguapopErrorMessage(payload any, status int) string {
	if text := linguapopString(payload); text != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if message := linguapopString(record[field]); message != "" {
				return message
			}
		}
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if message := linguapopString(item); message != "" {
					return message
				}
			}
		}
	}

	return fmt.Sprintf("Linguapop request failed with HTTP %d.", status)
}

func linguapopNormalizeInvitation(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Linguapop invitation response must be a JSON object.")
	}

	invitationID, ok := linguapopInteger(record["invitationId"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Linguapop invitation response field invitationId must be an integer.")
	}
	invitationURL := linguapopString(record["url"])
	if invitationURL == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, linguapopInvitationURLFormat, "url")
	}
	emailSent, ok := record["emailSent"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Linguapop invitation response field emailSent must be a boolean.")
	}

	return map[string]any{
		"invitationId":       invitationID,
		"externalIdentifier": linguapopNullableString(record["externalIdentifier"]),
		"url":                invitationURL,
		"emailSent":          emailSent,
		"kioskCode":          linguapopNullableString(record["kioskCode"]),
	}, nil
}

func linguapopString(value any) string {
	text, _ := value.(string)

	return strings.TrimSpace(text)
}

func linguapopNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func linguapopInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if number == float64(int(number)) {
			return int(number), true
		}
	}

	return 0, false
}

func linguapopRequiredBool(input map[string]any, name string) (bool, error) {
	value, ok := input[name].(bool)
	if !ok {
		return false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}

	return value, nil
}

func linguapopOptionalBool(input map[string]any, name string) (bool, bool, error) {
	value, present := input[name]
	if !present {
		return false, false, nil
	}
	flag, ok := value.(bool)
	if !ok {
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}

	return flag, true, nil
}
