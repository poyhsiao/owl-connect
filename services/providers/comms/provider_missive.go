package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const missiveAPIBaseURL = "https://public.missiveapp.com"

var missiveMailboxFilters = []string{
	"inbox", "all", "assigned", "closed", "snoozed", "flagged", "trashed", "junked", "drafts",
}

var missiveQueryFields = map[string][]string{
	"missive.list_organizations": {"limit", "offset"},
	"missive.list_contact_books": {"limit", "offset"},
	"missive.list_contacts":      {"contact_book", "order", "limit", "offset", "modified_since", "include_deleted", "search"},
	"missive.list_conversations": {"limit", "until", "inbox", "all", "assigned", "closed", "snoozed", "flagged", "trashed", "junked", "drafts", "shared_label", "team_inbox", "team_closed", "team_all", "organization", "email", "domain", "contact_organization"},
}

type missiveExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMissiveExecutor() *missiveExecutor {
	return &missiveExecutor{client: http.DefaultClient, baseURL: missiveAPIBaseURL}
}

func (e *missiveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Missive", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path, err := missivePath(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "missive.list_conversations" {
		if err := missiveValidateConversationFilters(req.Input); err != nil {
			return nil, err
		}
	}

	query := url.Values{}
	for _, key := range missiveQueryFields[req.ActionID] {
		if value := missiveQueryValue(req.Input[key]); value != "" {
			query.Set(key, value)
		}
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, missiveErrorMessage(payload)), secret)
	}

	switch req.ActionID {
	case "missive.get_contact":
		return map[string]any{"contact": missiveSingleResource(payload, "contacts")}, nil
	case "missive.get_conversation":
		return map[string]any{"conversation": missiveSingleResource(payload, "conversations")}, nil
	default:
		return payload, nil
	}
}

func missivePath(action string, input map[string]any) (string, error) {
	switch action {
	case "missive.list_users":
		return "/v1/users", nil
	case "missive.list_organizations":
		return "/v1/organizations", nil
	case "missive.list_teams":
		return "/v1/teams", nil
	case "missive.list_contact_books":
		return "/v1/contact_books", nil
	case "missive.list_contacts":
		return "/v1/contacts", nil
	case "missive.get_contact":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", err
		}
		return "/v1/contacts/" + providers.JSEncode(id), nil
	case "missive.list_conversations":
		return "/v1/conversations", nil
	case "missive.get_conversation":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", err
		}
		return "/v1/conversations/" + providers.JSEncode(id), nil
	default:
		return "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func missiveValidateConversationFilters(input map[string]any) error {
	hasMailbox := false
	for _, key := range missiveMailboxFilters {
		if value, ok := input[key].(bool); ok && value {
			hasMailbox = true
			break
		}
	}
	hasScoped := false
	for _, key := range []string{"shared_label", "team_inbox", "team_closed", "team_all"} {
		if _, ok := input[key].(string); ok {
			hasScoped = true
			break
		}
	}
	if !hasMailbox && !hasScoped {
		return contract.Errorf(contract.ErrInvalidInput, "list_conversations requires at least one mailbox, shared_label, or team filter.")
	}

	contactFilters := 0
	for _, key := range []string{"email", "domain", "contact_organization"} {
		if _, ok := input[key].(string); ok {
			contactFilters++
		}
	}
	if contactFilters > 1 {
		return contract.Errorf(contract.ErrInvalidInput, "list_conversations accepts only one of email, domain, or contact_organization.")
	}

	return nil
}

func missiveSingleResource(payload any, key string) map[string]any {
	object, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	if items, ok := object[key].([]any); ok && len(items) > 0 {
		if record, ok := items[0].(map[string]any); ok {
			return record
		}
	}
	if record, ok := object[key].(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func missiveQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

func missiveErrorMessage(payload any) string {
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "errors"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}
