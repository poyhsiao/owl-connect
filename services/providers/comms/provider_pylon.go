package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const pylonAPIBaseURL = "https://api.usepylon.com"

type pylonExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPylonExecutor() *pylonExecutor {
	return &pylonExecutor{client: http.DefaultClient, baseURL: pylonAPIBaseURL}
}

type pylonRoute struct {
	method     string
	path       string
	suffix     string
	pathID     bool
	query      []string
	required   []string
	bodyKeys   []string
	listKey    string
	singleKey  string
	pagination bool
}

var pylonRoutes = map[string]pylonRoute{
	"pylon.get_me": {
		path: "/me", singleKey: "organization",
	},
	"pylon.list_issues": {
		path: "/issues", query: []string{"start_time", "end_time", "cursor", "limit"},
		required: []string{"start_time", "end_time"}, listKey: "issues",
	},
	"pylon.get_issue": {
		path: "/issues/", pathID: true, singleKey: "issue",
	},
	"pylon.create_issue": {
		method: http.MethodPost, path: "/issues",
		bodyKeys: []string{"title", "body_html", "account_id", "requester_id", "requester_email", "requester_name",
			"requester_avatar_url", "user_id", "contact_id", "assignee_id", "team_id", "priority", "tags",
			"attachment_urls", "author_unverified", "created_at", "custom_fields", "destination_metadata"},
		singleKey: "issue",
	},
	"pylon.update_issue": {
		method: http.MethodPatch, path: "/issues/", pathID: true,
		bodyKeys: []string{"title", "state", "type", "account_id", "requester_id", "assignee_id", "team_id",
			"customer_portal_visible", "tags", "custom_fields"},
		singleKey: "issue",
	},
	"pylon.list_issue_messages": {
		path: "/issues/", pathID: true, suffix: "/messages", query: []string{"cursor", "limit"}, listKey: "messages",
	},
	"pylon.create_issue_note": {
		method: http.MethodPost, path: "/issues/", pathID: true, suffix: "/note",
		bodyKeys:  []string{"body_html", "attachment_urls", "message_id", "thread_id", "thread_name", "user_id"},
		singleKey: "note",
	},
	"pylon.get_account": {
		path: "/accounts/", pathID: true, singleKey: "account",
	},
	"pylon.search_accounts": {
		method: http.MethodPost, path: "/accounts/search",
		bodyKeys: []string{"filter", "search_text", "cursor", "limit"}, listKey: "accounts",
	},
	"pylon.create_account": {
		method: http.MethodPost, path: "/accounts",
		bodyKeys: []string{"name", "account_type", "domains", "primary_domain", "external_ids", "tags",
			"owner_id", "logo_url", "custom_fields"},
		singleKey: "account",
	},
	"pylon.get_contact": {
		path: "/contacts/", pathID: true, query: []string{"cursor", "limit"},
		required: []string{"limit"}, singleKey: "contact", pagination: true,
	},
	"pylon.search_contacts": {
		method: http.MethodPost, path: "/contacts/search",
		bodyKeys: []string{"filter", "search_text", "cursor", "limit"}, listKey: "contacts",
	},
	"pylon.create_contact": {
		method: http.MethodPost, path: "/contacts",
		bodyKeys: []string{"name", "email", "account_id", "account_external_id", "avatar_url", "external_ids",
			"phone_numbers", "primary_phone_number", "portal_role", "portal_role_id", "custom_fields"},
		singleKey: "contact",
	},
}

func (e *pylonExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := pylonRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Pylon", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID == "pylon.update_issue" {
		mutable := false
		for _, key := range route.bodyKeys {
			if _, ok := input[key]; ok {
				mutable = true
				break
			}
		}
		if !mutable {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one mutable issue field is required.")
		}
	}
	for _, name := range route.required {
		value, ok := input[name]
		if !ok || value == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
		if text, isString := value.(string); isString && strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	}
	if req.ActionID == "pylon.list_issues" {
		if err := pylonValidateRange(input); err != nil {
			return nil, err
		}
	}

	path := route.path
	if route.pathID {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	path += route.suffix
	query := url.Values{}
	for _, key := range route.query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method: route.method,
		URL:    target,
		Headers: map[string]string{
			"Authorization": auth.HeaderValue,
			"content-type":  "application/json",
		},
	}
	if len(route.bodyKeys) > 0 {
		body := map[string]any{}
		for _, key := range route.bodyKeys {
			if value, ok := input[key]; ok {
				body[key] = value
			}
		}
		if len(body) > 0 {
			call.Body = body
		}
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(pylonStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pylon returned an invalid payload.")
	}
	result := map[string]any{"request_id": providers.ProviderNullableString(record["request_id"])}
	data := record["data"]
	if route.listKey != "" {
		items, ok := data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pylon returned an invalid list payload.")
		}
		result[route.listKey] = items
		result["pagination"] = providers.ProviderNullableObject(record["pagination"])
		return result, nil
	}
	object, ok := data.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pylon %s was missing from the response.", route.singleKey)
	}
	result[route.singleKey] = object
	if route.pagination {
		result["pagination"] = providers.ProviderNullableObject(record["pagination"])
	}
	return result, nil
}

func pylonValidateRange(input map[string]any) error {
	start, err := time.Parse(time.RFC3339, providers.ProviderStringValue(input["start_time"]))
	if err != nil {
		return nil
	}
	end, err := time.Parse(time.RFC3339, providers.ProviderStringValue(input["end_time"]))
	if err != nil {
		return nil
	}
	if start.After(end) {
		return contract.Errorf(contract.ErrInvalidInput, "start_time must be earlier than or equal to end_time.")
	}
	if end.Sub(start) > 30*24*time.Hour {
		return contract.Errorf(contract.ErrInvalidInput, "The list_issues time range must not exceed 30 days.")
	}
	return nil
}

func pylonStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok {
			parts := make([]string, 0, len(errors))
			for _, item := range errors {
				if text, ok := item.(string); ok && text != "" {
					parts = append(parts, text)
				}
			}
			message = strings.Join(parts, "; ")
		}
		if message == "" {
			message = providers.ProviderErrorMessage(record)
		}
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", strconv.Itoa(status)+": "+message)
	}
	return providers.ProviderStatusError(status, message)
}
