package productivity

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

const basinBaseURL = "https://usebasin.com"

// basinExecutor implements the Basin project, form, submission and webhook
// actions.
type basinExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBasinExecutor() *basinExecutor {
	return &basinExecutor{client: http.DefaultClient, baseURL: basinBaseURL}
}

func (e *basinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Basin", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	method, path, query, body, err := basinActionRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth.HeaderValue, secret, method, path, query, body, false)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "basin.delete_submission" {
		return map[string]any{"success": true}, nil
	}

	return payload, nil
}

// QueryIdentity lists projects to prove the API key works.
func (e *basinExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Basin", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, auth.HeaderValue, secret, http.MethodGet, "/api/v1/projects", url.Values{"page": {"1"}}, nil, true); err != nil {
		return "", err
	}

	return "basin", nil
}

func basinActionRequest(action string, input map[string]any) (string, string, url.Values, any, error) {
	switch action {
	case "basin.list_projects":
		return http.MethodGet, "/api/v1/projects", basinListQuery(input), nil, nil
	case "basin.get_project":
		id, err := basinPositiveID(input, "project_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/api/v1/projects/" + strconv.Itoa(id), nil, nil, nil
	case "basin.create_project":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/api/v1/projects/", nil, map[string]any{"project": map[string]any{"name": name}}, nil
	case "basin.update_project":
		id, err := basinPositiveID(input, "project_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPut, "/api/v1/projects/" + strconv.Itoa(id), nil, map[string]any{"project": map[string]any{"name": name}}, nil
	case "basin.delete_project":
		id, err := basinPositiveID(input, "project_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodDelete, "/api/v1/projects/" + strconv.Itoa(id), nil, nil, nil
	case "basin.list_forms":
		return http.MethodGet, "/api/v1/forms", basinListQuery(input), nil, nil
	case "basin.get_form":
		id, err := basinFormID(input)
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/api/v1/forms/" + url.PathEscape(id), nil, nil, nil
	case "basin.create_form":
		for _, name := range []string{"name", "timezone"} {
			if _, err := providers.ProviderInputString(input, name); err != nil {
				return "", "", nil, nil, err
			}
		}
		if _, err := basinPositiveID(input, "project_id"); err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/api/v1/forms/", nil, map[string]any{"form": basinFormFields(input)}, nil
	case "basin.update_form":
		id, err := basinFormID(input)
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPut, "/api/v1/forms/" + url.PathEscape(id), nil, map[string]any{"form": basinFormFields(input)}, nil
	case "basin.delete_form":
		id, err := basinFormID(input)
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodDelete, "/api/v1/forms/" + url.PathEscape(id), nil, nil, nil
	case "basin.list_submissions":
		query := url.Values{}
		for _, name := range []string{"form_id", "filter_by", "query", "order_by", "date_range"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
				query.Set(name, value)
			}
		}
		return http.MethodGet, "/api/v1/submissions/", query, nil, nil
	case "basin.get_submission":
		id, err := basinPositiveID(input, "submission_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/api/v1/submissions/" + strconv.Itoa(id), nil, nil, nil
	case "basin.delete_submission":
		id, err := basinPositiveID(input, "submission_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodDelete, "/api/v1/submissions/" + strconv.Itoa(id), nil, nil, nil
	case "basin.list_form_webhooks":
		return http.MethodGet, "/api/v1/form_webhooks", basinListQuery(input), nil, nil
	case "basin.get_form_webhook":
		id, err := basinPositiveID(input, "webhook_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/api/v1/form_webhooks/" + strconv.Itoa(id), nil, nil, nil
	case "basin.create_form_webhook":
		if _, err := basinPositiveID(input, "form_id"); err != nil {
			return "", "", nil, nil, err
		}
		for _, name := range []string{"name", "url"} {
			if _, err := providers.ProviderInputString(input, name); err != nil {
				return "", "", nil, nil, err
			}
		}
		return http.MethodPost, "/api/v1/form_webhooks/", nil, map[string]any{"form_webhook": basinWebhookFields(input)}, nil
	case "basin.update_form_webhook":
		id, err := basinPositiveID(input, "webhook_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPut, "/api/v1/form_webhooks/" + strconv.Itoa(id), nil, map[string]any{"form_webhook": basinWebhookFields(input)}, nil
	case "basin.delete_form_webhook":
		id, err := basinPositiveID(input, "webhook_id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodDelete, "/api/v1/form_webhooks/" + strconv.Itoa(id), nil, nil, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func basinListQuery(input map[string]any) url.Values {
	query := url.Values{}
	if page, ok, err := providers.ProviderOptionalNumber(input, "page"); err == nil && ok {
		query.Set("page", strconv.FormatFloat(page, 'f', -1, 64))
	}
	if search := strings.TrimSpace(providers.ProviderOptionalString(input, "query")); search != "" {
		query.Set("query", search)
	}

	return query
}

func basinFormID(input map[string]any) (string, error) {
	id, err := providers.ProviderInputString(input, "form_id")
	if err != nil {
		return "", err
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return "", contract.Errorf(contract.ErrInvalidInput, "form_id may contain only letters, digits, '-' and '_'.")
		}
	}

	return id, nil
}

func basinPositiveID(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

var basinFormFieldNames = []string{
	"name", "timezone", "project_id", "redirect_url", "use_ajax",
	"notification_emails", "notification_cc_emails", "notification_bcc_emails",
	"notification_subject", "notification_from_name", "autoreply", "autoreply_body",
	"autoreply_subject", "autoreply_from_name", "autoreply_greeting", "autoreply_name",
	"autoreply_title", "autoreply_email", "force_recaptcha", "force_hcaptcha",
	"force_turnstile", "honeypot_field", "retention_days", "allowed_domains",
	"blocked_domains", "duplicate_filter", "smtp_email_validation",
}

var basinWebhookFieldNames = []string{"form_id", "name", "url", "format", "enabled", "trigger_when_spam"}

func basinFormFields(input map[string]any) map[string]any {
	return basinFields(input, basinFormFieldNames)
}

func basinWebhookFields(input map[string]any) map[string]any {
	return basinFields(input, basinWebhookFieldNames)
}

func basinFields(input map[string]any, names []string) map[string]any {
	fields := map[string]any{}
	for _, name := range names {
		value, ok := input[name]
		if !ok || value == nil {
			continue
		}
		if name == "allowed_domains" || name == "blocked_domains" {
			fields[name] = basinStringArray(value)
			continue
		}
		fields[name] = value
	}

	return fields
}

func basinStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func (e *basinExecutor) request(ctx context.Context, token, secret, method, path string, query url.Values, body any, validate bool) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": token},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := map[string]any{}
	text := strings.TrimSpace(string(raw))
	if text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Basin returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		return nil, basinStatusError(status, payload, validate)
	}
	if text == "" {
		payload = map[string]any{"success": true}
	}

	return payload, nil
}

func basinStatusError(status int, payload map[string]any, validate bool) error {
	message := basinErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("Basin request failed with status %d", status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized:
		if validate {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return providers.ProviderStatusError(status, message)
	case status == http.StatusForbidden || status == http.StatusNotFound:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func basinErrorMessage(payload map[string]any) string {
	if message, ok := payload["error"].(string); ok && message != "" {
		return message
	}
	if message, ok := payload["message"].(string); ok && message != "" {
		return message
	}
	if errors, ok := payload["errors"].(map[string]any); ok {
		for _, value := range errors {
			if message, ok := value.(string); ok && message != "" {
				return message
			}
			if messages, ok := value.([]any); ok && len(messages) > 0 {
				if message, ok := messages[0].(string); ok && message != "" {
					return message
				}
			}
		}
	}

	return ""
}

type basinProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewBasinProxy() *basinProxy {
	return &basinProxy{
		baseURL: basinBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Authorization", "Token " + apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *basinProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Basin")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Basin Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
