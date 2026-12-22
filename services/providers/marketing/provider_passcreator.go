package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	passcreatorBaseURL      = "https://app.passcreator.com"
	passcreatorPassPath     = "/api/v3/pass"
	passcreatorTemplatePath = "/api/pass-template"
)

// PasscreatorExecutor implements the Passcreator template and pass actions.
type PasscreatorExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewPasscreatorExecutor() *PasscreatorExecutor {
	return &PasscreatorExecutor{}
}

func (e *PasscreatorExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return passcreatorBaseURL
}

func (e *PasscreatorExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *PasscreatorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "passcreator.list_pass_templates", "passcreator.get_pass_template_fields", "passcreator.create_pass", "passcreator.list_passes":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Passcreator", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "passcreator.list_pass_templates":
		payload, err := e.request(ctx, auth, http.MethodGet, e.baseURL()+passcreatorTemplatePath, nil)
		if err != nil {
			return nil, err
		}

		return passcreatorArray(payload, "Passcreator pass template response")
	case "passcreator.get_pass_template_fields":
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		endpoint := e.baseURL() + passcreatorTemplatePath + "/" + url.PathEscape(strings.TrimSpace(templateID)) + "?zapierStyle=true"
		payload, err := e.request(ctx, auth, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}

		return passcreatorArray(payload, "Passcreator pass template field response")
	case "passcreator.create_pass":
		data, ok := req.Input["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data is required")
		}

		return e.request(ctx, auth, http.MethodPost, e.baseURL()+passcreatorPassPath+"?async=false", map[string]any{"data": data})
	default:
		endpoint, err := e.listPassesURL(req.Input)
		if err != nil {
			return nil, err
		}

		return e.request(ctx, auth, http.MethodGet, endpoint, nil)
	}
}

func (e *PasscreatorExecutor) listPassesURL(input map[string]any) (string, error) {
	if nextPage := strings.TrimSpace(providers.ProviderOptionalString(input, "nextPage")); nextPage != "" {
		for _, name := range []string{"pageSize", "formatKeyAdditionalProperties", "segmentId", "query", "fields"} {
			if input[name] != nil {
				return "", contract.Errorf(contract.ErrInvalidInput, "nextPage cannot be combined with pageSize, formatKeyAdditionalProperties, segmentId, query, or fields")
			}
		}

		return e.normalizeNextPage(nextPage)
	}

	query := url.Values{}
	if input["pageSize"] != nil {
		pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize")
		if err != nil {
			return "", err
		}
		if !ok || pageSize < 1 {
			return "", contract.Errorf(contract.ErrInvalidInput, "pageSize must be a positive integer")
		}
		query.Set("pageSize", strconv.Itoa(pageSize))
	}
	if format := strings.TrimSpace(providers.ProviderOptionalString(input, "formatKeyAdditionalProperties")); format != "" {
		query.Set("formatKeyAdditionalProperties", format)
	}
	segmentID := strings.TrimSpace(providers.ProviderOptionalString(input, "segmentId"))
	queryObject, _ := input["query"].(map[string]any)
	if segmentID != "" && queryObject != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "segmentId and query are alternative filter modes and cannot be combined")
	}
	if segmentID != "" {
		query.Set("segmentId", segmentID)
	}
	if queryObject != nil {
		raw, err := json.Marshal(queryObject)
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "query must be JSON serializable")
		}
		query.Set("query", base64.RawURLEncoding.EncodeToString(raw))
	}
	if input["fields"] != nil {
		items, ok := input["fields"].([]any)
		if !ok {
			return "", contract.Errorf(contract.ErrInvalidInput, "fields must be a non-empty array of strings")
		}
		fields := make([]string, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return "", contract.Errorf(contract.ErrInvalidInput, "fields must be a non-empty array of strings")
			}
			fields = append(fields, strings.TrimSpace(text))
		}
		query.Set("fields", strings.Join(fields, ","))
	}

	endpoint := e.baseURL() + passcreatorPassPath
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	return endpoint, nil
}

func (e *PasscreatorExecutor) normalizeNextPage(value string) (string, error) {
	candidate, err := url.Parse(value)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "nextPage must be a valid URL")
	}
	base, _ := url.Parse(e.baseURL())
	if candidate.Scheme != base.Scheme || candidate.Host != base.Host || candidate.Path != passcreatorPassPath ||
		candidate.User != nil || candidate.Fragment != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "nextPage must target %s%s", e.baseURL(), passcreatorPassPath)
	}
	endpoint := e.baseURL() + passcreatorPassPath
	if candidate.RawQuery != "" {
		endpoint += "?" + candidate.RawQuery
	}

	return endpoint, nil
}

func (e *PasscreatorExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, endpoint string, body map[string]any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, err := passcreatorPayload(raw, status)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, passcreatorStatusError(status, passcreatorErrorMessage(payload))
	}
	if record, ok := payload.(map[string]any); ok && record["success"] == false {
		reported := http.StatusOK
		if code, ok := passcreatorInteger(record["statusCode"]); ok {
			reported = code
		}

		return nil, passcreatorStatusError(reported, passcreatorErrorMessage(payload))
	}

	return payload, nil
}

func passcreatorPayload(raw []byte, status int) (any, error) {
	text := string(raw)
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Passcreator returned invalid JSON")
		}

		return map[string]any{"message": strings.TrimSpace(text)}, nil
	}

	return payload, nil
}

func passcreatorStatusError(status int, message string) error {
	if message == "" {
		message = fmt.Sprintf("Passcreator request failed with status %d", status)
	}

	if status < 400 {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, message)
}

func passcreatorErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	if description, ok := record["description"].(string); ok && description != "" {
		return description
	}
	if text, ok := record["error"].(string); ok && text != "" {
		return text
	}
	if errors, ok := record["errors"].([]any); ok {
		messages := make([]string, 0, len(errors))
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				messages = append(messages, strings.TrimSpace(text))
			} else if errorRecord, ok := item.(map[string]any); ok {
				for _, field := range []string{"description", "message"} {
					if text, ok := errorRecord[field].(string); ok && text != "" {
						messages = append(messages, text)
						break
					}
				}
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}

	return ""
}

func passcreatorArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", label)
	}

	return items, nil
}

func passcreatorInteger(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return 0, false
	}

	return int(number), true
}
