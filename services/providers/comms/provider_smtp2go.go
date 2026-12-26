package comms

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const smtp2goAPIBaseURL = "https://api.smtp2go.com/v3"

type smtp2goExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSmtp2goExecutor() *smtp2goExecutor {
	return &smtp2goExecutor{client: http.DefaultClient, baseURL: smtp2goAPIBaseURL}
}

var smtp2goBodyFields = map[string][]string{
	"send_email": {"sender", "to", "cc", "bcc", "subject", "html_body", "text_body", "custom_headers",
		"template_id", "template_data", "schedule", "fastaccept"},
	"search_activity": {"start_date", "end_date", "search", "search_email_id", "search_subject", "search_sender",
		"search_recipient", "search_usernames", "subaccounts", "limit", "continue_token", "only_latest",
		"only_latest_by_sent", "event_types", "include_headers", "custom_headers", "region"},
	"get_email_summary":         {"username"},
	"view_api_key_permissions":  {},
	"list_sender_domains":       {"domain", "subaccount_id"},
	"list_single_sender_emails": {"email_address", "subaccount_id"},
	"search_email_templates":    {"fuzzy_search", "search_terms", "tags", "sort_direction", "page_size", "continue_token"},
	"get_email_template":        {"id"},
}

var smtp2goPaths = map[string]string{
	"send_email":                "/email/send",
	"search_activity":           "/activity/search",
	"get_email_summary":         "/stats/email_summary",
	"view_api_key_permissions":  "/api_keys/permissions",
	"list_sender_domains":       "/domain/view",
	"list_single_sender_emails": "/single_sender_emails/view",
	"search_email_templates":    "/template/search",
	"get_email_template":        "/template/view",
}

func (e *smtp2goExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SMTP2GO", providers.APIKeyHeader("X-Smtp2go-Api-Key", ""))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "smtp2go.")
	path, ok := smtp2goPaths[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if action == "send_email" {
		if providers.ProviderOptionalString(input, "template_id") == "" {
			if providers.ProviderOptionalString(input, "subject") == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "subject is required when template_id is not provided")
			}
			if providers.ProviderOptionalString(input, "html_body") == "" && providers.ProviderOptionalString(input, "text_body") == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "html_body or text_body is required when template_id is not provided")
			}
		}
	}
	if action == "get_email_template" {
		if _, err := providers.ProviderInputString(input, "id"); err != nil {
			return nil, err
		}
	}

	body := map[string]any{}
	for _, field := range smtp2goBodyFields[action] {
		if value, exists := input[field]; exists && value != nil {
			body[field] = value
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"X-Smtp2go-Api-Key": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "SMTP2GO")
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SMTP2GO returned an invalid payload")
	}
	requestID, _ := record["request_id"].(string)
	data, _ := record["data"].(map[string]any)
	if action == "view_api_key_permissions" {
		return map[string]any{"requestId": requestID, "permissions": smtp2goPermissions(record["data"]), "data": record["data"]}, nil
	}
	if data == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SMTP2GO %s response missing data", path)
	}
	if requestID == "" {
		requestID, _ = data["request_id"].(string)
	}
	result := map[string]any{"requestId": requestID, "data": data}
	switch action {
	case "send_email":
		result["succeeded"] = smtp2goInt(data["succeeded"])
		result["failed"] = smtp2goInt(data["failed"])
		result["failures"] = smtp2goObjects(data["failures"])
		result["emailId"] = smtp2goNullableString(data["email_id"])
		result["scheduleId"] = smtp2goNullableString(data["schedule_id"])
	case "search_activity":
		result["events"] = smtp2goObjects(data["events"])
		result["totalEvents"] = smtp2goInt(data["total_events"])
		result["continueToken"] = smtp2goNullableString(data["continue_token"])
	case "get_email_summary":
		result["summary"] = data
	case "list_sender_domains":
		result["domains"] = smtp2goObjects(data["domains"])
	case "list_single_sender_emails":
		result["senders"] = smtp2goObjects(data["senders"])
	case "search_email_templates":
		result["templates"] = smtp2goObjects(data["templates"])
		result["totalCount"] = smtp2goInt(data["total_count"])
		result["continueToken"] = smtp2goNullableString(data["continue_token"])
	case "get_email_template":
		result["template"] = data
	}
	return result, nil
}

func smtp2goInt(value any) int {
	number, ok := providers.ProviderInteger(value)
	if !ok {
		return 0
	}
	return number
}

func smtp2goNullableString(value any) any {
	text, _ := value.(string)
	return text
}

func smtp2goObjects(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(map[string]any); ok {
			out = append(out, item)
		}
	}
	return out
}

func smtp2goPermissions(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	if record, ok := value.(map[string]any); ok {
		return smtp2goPermissions(record["data"])
	}
	return []any{}
}
