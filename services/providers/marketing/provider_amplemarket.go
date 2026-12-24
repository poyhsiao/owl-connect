package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const amplemarketBaseURL = "https://api.amplemarket.com"

// amplemarketExecutor implements the Amplemarket contact, lead list and task actions.
type amplemarketExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAmplemarketExecutor() *amplemarketExecutor {
	return &amplemarketExecutor{client: http.DefaultClient, baseURL: amplemarketBaseURL}
}

func (e *amplemarketExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "amplemarket.get_account_details",
		"amplemarket.get_contact", "amplemarket.get_contact_by_email", "amplemarket.list_contacts",
		"amplemarket.list_lead_lists", "amplemarket.get_lead_list",
		"amplemarket.list_tasks", "amplemarket.complete_task", "amplemarket.skip_task",
		"amplemarket.list_task_statuses", "amplemarket.list_task_types":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Amplemarket", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "amplemarket.get_account_details":
		payload, err := e.request(ctx, auth, secret, "/account-info", nil, "")
		if err != nil {
			return nil, err
		}
		return map[string]any{"account": amplemarketAccount(payload)}, nil
	case "amplemarket.get_contact":
		id, err := amplemarketRequiredInput(req.Input, "id")
		if err != nil {
			return nil, err
		}
		return e.namedResource(ctx, auth, secret, "/contacts/"+url.PathEscape(id), "contact", "")
	case "amplemarket.get_contact_by_email":
		email, err := amplemarketRequiredInput(req.Input, "email")
		if err != nil {
			return nil, err
		}
		return e.namedResource(ctx, auth, secret, "/contacts/email/"+url.PathEscape(email), "contact", "")
	case "amplemarket.list_contacts":
		return e.listContacts(ctx, auth, secret, req.Input)
	case "amplemarket.list_lead_lists":
		query, err := amplemarketCursorQuery(req.Input, []amplemarketQueryField{
			{"status", "status"},
			{"owner_id", "owner_id"},
			{"owner_email", "owner_email"},
		})
		if err != nil {
			return nil, err
		}
		return e.paginated(ctx, auth, secret, "/lead-lists", query, "lead_lists")
	case "amplemarket.get_lead_list":
		id, err := amplemarketRequiredInput(req.Input, "id")
		if err != nil {
			return nil, err
		}
		return e.namedResource(ctx, auth, secret, "/lead-lists/"+url.PathEscape(id), "lead_list", "")
	case "amplemarket.list_tasks":
		query, err := amplemarketCursorQuery(req.Input, []amplemarketQueryField{
			{"status", "status"},
			{"type", "type"},
			{"user_id", "user_id"},
			{"user_email", "user_email"},
		})
		if err != nil {
			return nil, err
		}
		return e.paginated(ctx, auth, secret, "/tasks", query, "tasks")
	case "amplemarket.complete_task", "amplemarket.skip_task":
		id, err := amplemarketRequiredInput(req.Input, "id")
		if err != nil {
			return nil, err
		}
		suffix := "/complete"
		if req.ActionID == "amplemarket.skip_task" {
			suffix = "/skip"
		}
		return e.namedResource(ctx, auth, secret, "/tasks/"+url.PathEscape(id)+suffix, "task", http.MethodPatch)
	case "amplemarket.list_task_statuses":
		return e.request(ctx, auth, secret, "/tasks/statuses", nil, "")
	default: // amplemarket.list_task_types
		return e.request(ctx, auth, secret, "/tasks/types", nil, "")
	}
}

func (e *amplemarketExecutor) namedResource(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	path string,
	key string,
	method string,
) (any, error) {
	payload, err := e.request(ctx, auth, secret, path, nil, method)
	if err != nil {
		return nil, err
	}
	value, err := amplemarketUnwrap(payload, key)
	if err != nil {
		return nil, err
	}

	return map[string]any{key: value}, nil
}

func (e *amplemarketExecutor) paginated(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	path string,
	query url.Values,
	key string,
) (any, error) {
	payload, err := e.request(ctx, auth, secret, path, query, "")
	if err != nil {
		return nil, err
	}

	return amplemarketPaginated(payload, key)
}

func (e *amplemarketExecutor) listContacts(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	input map[string]any,
) (any, error) {
	ids, err := amplemarketStringArray(input["ids"], "ids")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for _, id := range ids {
		query.Add("ids[]", id)
	}
	payload, err := e.request(ctx, auth, secret, "/contacts", query, "")
	if err != nil {
		return nil, err
	}

	contacts := []any{}
	if record, ok := payload.(map[string]any); ok {
		if items, ok := record["contacts"].([]any); ok {
			contacts = items
		} else if items, ok := record["data"].([]any); ok {
			contacts = items
		}
	} else if items, ok := payload.([]any); ok {
		contacts = items
	}

	return map[string]any{"contacts": contacts}, nil
}

func (e *amplemarketExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	path string,
	query url.Values,
	method string,
) (any, error) {
	endpoint := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := amplemarketPayload(raw, status)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(amplemarketStatusError(status, payload), secret)
	}

	return payload, nil
}

type amplemarketQueryField struct {
	input string
	query string
}

func amplemarketCursorQuery(input map[string]any, fields []amplemarketQueryField) (url.Values, error) {
	query := url.Values{}
	if size, ok, err := providers.ProviderOptionalInt(input, "page_size"); err != nil {
		return nil, err
	} else if ok {
		if size < 1 || size > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page_size must be between 1 and 100.")
		}
		query.Set("page[size]", strconv.Itoa(size))
	}
	for _, name := range []string{"page_after", "page_before"} {
		if text, ok := input[name].(string); ok {
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				query.Set("page["+strings.TrimPrefix(name, "page_")+"]", trimmed)
			}
		}
	}
	for _, field := range fields {
		value, ok := input[field.input]
		if !ok || value == nil {
			continue
		}
		text, ok := value.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", field.input)
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			query.Set(field.query, trimmed)
		}
	}

	return query, nil
}

func amplemarketRequiredInput(input map[string]any, name string) (string, error) {
	value, ok := input[name].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
	}

	return strings.TrimSpace(value), nil
}

func amplemarketStringArray(value any, field string) ([]string, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", field)
	}
	values := make([]string, 0, len(items))
	for index, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s[%d] must be a non-empty string.", field, index)
		}
		values = append(values, strings.TrimSpace(text))
	}

	return values, nil
}

func amplemarketAccount(payload any) map[string]any {
	record, _ := payload.(map[string]any)
	account := map[string]any{}
	for _, field := range []string{"id", "name"} {
		if value, ok := record[field]; ok {
			account[field] = value
		}
	}

	return account
}

func amplemarketPayload(raw []byte, status int) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Amplemarket returned malformed JSON.")
		}
		return map[string]any{"message": strings.TrimSpace(string(raw))}, nil
	}

	return value, nil
}

func amplemarketStatusError(status int, payload any) error {
	message := amplemarketErrorMessage(payload)
	if message == "" {
		message = "Amplemarket request failed with " + strconv.Itoa(status)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(status, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status >= 500 {
		return providers.ProviderStatusError(status, message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}

func amplemarketErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if message, ok := record[field].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if errors, ok := record["_errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, field := range []string{"detail", "title", "code"} {
				if message, ok := first[field].(string); ok && strings.TrimSpace(message) != "" {
					return strings.TrimSpace(message)
				}
			}
		}
	}

	return ""
}

func amplemarketUnwrap(payload any, key string) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Amplemarket response must be an object.")
	}
	if value, ok := record[key].(map[string]any); ok {
		return value, nil
	}

	return record, nil
}

func amplemarketPaginated(payload any, key string) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Amplemarket paginated response must be an object.")
	}
	links, ok := record["_links"].(map[string]any)
	if !ok {
		links = map[string]any{}
	}
	items, ok := record[key].([]any)
	if !ok {
		items = []any{}
	}

	return map[string]any{
		key:              items,
		"_links":         links,
		"nextCursor":     amplemarketCursorFromLink(links["next"]),
		"previousCursor": amplemarketCursorFromLink(links["prev"]),
	}, nil
}

func amplemarketCursorFromLink(link any) any {
	record, ok := link.(map[string]any)
	if !ok {
		return nil
	}
	href, ok := record["href"].(string)
	if !ok || strings.TrimSpace(href) == "" {
		return nil
	}
	parsed, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return nil
	}
	query := parsed.Query()
	if cursor := query.Get("page[after]"); cursor != "" {
		return cursor
	}
	if cursor := query.Get("page[before]"); cursor != "" {
		return cursor
	}

	return nil
}

// amplemarketProxy forwards caller requests to the Amplemarket API with the stored key.
type amplemarketProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAmplemarketProxy() *amplemarketProxy {
	return &amplemarketProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Bearer " + apiKey
		},
	}}
}

func (p *amplemarketProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Amplemarket", true)
	if err != nil {
		return nil, err
	}
	if req.Headers == nil {
		req.Headers = map[string][]string{}
	}
	req.Headers["accept"] = []string{"application/json"}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": amplemarketBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Amplemarket Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
