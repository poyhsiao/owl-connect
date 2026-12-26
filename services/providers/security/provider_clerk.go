package security

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const clerkAPIBaseURL = "https://api.clerk.com/v1"

// clerkExecutor implements the Clerk user administration actions.
type clerkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClerkExecutor() *clerkExecutor {
	return &clerkExecutor{client: http.DefaultClient, baseURL: clerkAPIBaseURL}
}

var clerkActionNames = map[string]bool{
	"clerk.list_users":           true,
	"clerk.count_users":          true,
	"clerk.get_user":             true,
	"clerk.create_user":          true,
	"clerk.update_user":          true,
	"clerk.update_user_metadata": true,
	"clerk.delete_user":          true,
	"clerk.ban_user":             true,
	"clerk.unban_user":           true,
	"clerk.lock_user":            true,
	"clerk.unlock_user":          true,
}

func (e *clerkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !clerkActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Clerk", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "clerk.list_users":
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/users", clerkUserFilterQuery(req.Input, "order_by", "limit", "offset"), nil)
		if err != nil {
			return nil, err
		}
		return e.clerkListUsers(ctx, auth, secret, req.Input, payload)
	case "clerk.count_users":
		return e.request(ctx, auth, secret, http.MethodGet, "/users/count", clerkUserFilterQuery(req.Input), nil)
	case "clerk.get_user":
		return e.userAction(ctx, auth, secret, req.Input, http.MethodGet, "", nil)
	case "clerk.create_user":
		return e.userAction(ctx, auth, secret, req.Input, http.MethodPost, "", nil)
	case "clerk.update_user":
		return e.userAction(ctx, auth, secret, req.Input, http.MethodPatch, "", nil)
	case "clerk.update_user_metadata":
		return e.userAction(ctx, auth, secret, req.Input, http.MethodPatch, "/metadata", nil)
	case "clerk.delete_user":
		id, err := providers.ProviderInputString(req.Input, "user_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodDelete, "/users/"+providers.JSEncode(id), nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"deleted_object": payload}, nil
	case "clerk.ban_user", "clerk.unban_user", "clerk.lock_user", "clerk.unlock_user":
		id, err := providers.ProviderInputString(req.Input, "user_id")
		if err != nil {
			return nil, err
		}
		action := strings.TrimPrefix(req.ActionID, "clerk.")
		action = strings.TrimSuffix(action, "_user")
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/users/"+providers.JSEncode(id)+"/"+action, nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// userAction runs the user read/create/update actions, which share the
// {user} envelope.
func (e *clerkExecutor) userAction(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any, method, suffix string, query url.Values) (any, error) {
	path := "/users"
	var body map[string]any
	if id := providers.ProviderOptionalString(input, "user_id"); id != "" {
		path += "/" + providers.JSEncode(id)
	} else if method != http.MethodPost {
		return nil, contract.Errorf(contract.ErrInvalidInput, "user_id must be a non-empty string.")
	}
	path += suffix
	if method == http.MethodPost || method == http.MethodPatch {
		body = input
		if method == http.MethodPatch {
			body = clerkWithout(input, "user_id")
		}
	}
	payload, err := e.request(ctx, auth, secret, method, path, query, body)
	if err != nil {
		return nil, err
	}

	return map[string]any{"user": payload}, nil
}

func (e *clerkExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body map[string]any) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var payload any
	if body != nil {
		payload = clerkCompact(body)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    payload,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	parsed, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		parsed = strings.TrimSpace(string(raw))
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(clerkErrorMessage(parsed, status), secret)
		switch {
		case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
			return nil, providers.ProviderStatusError(http.StatusBadRequest, message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return parsed, nil
}

// clerkListUsers converts Clerk's array or paginated object list responses.
// When the response omits total_count, the full matching-user count is fetched
// from /users/count with the same filters instead of using the page length.
func (e *clerkExecutor) clerkListUsers(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any, payload any) (any, error) {
	count := func() (int, error) {
		countPayload, err := e.request(ctx, auth, secret, http.MethodGet, "/users/count", clerkUserFilterQuery(input), nil)
		if err != nil {
			return 0, err
		}
		record, ok := countPayload.(map[string]any)
		if !ok {
			return 0, contract.Errorf(contract.ErrProviderRequest, "Clerk returned an invalid users/count response.")
		}
		total, ok := record["total_count"].(float64)
		if !ok {
			return 0, contract.Errorf(contract.ErrProviderRequest, "Clerk returned an invalid users/count total_count.")
		}

		return int(total), nil
	}

	if users, ok := payload.([]any); ok {
		total, err := count()
		if err != nil {
			return nil, err
		}
		return map[string]any{"users": users, "total_count": total}, nil
	}
	if record, ok := payload.(map[string]any); ok {
		if data, ok := record["data"].([]any); ok {
			if supplied, ok := record["total_count"].(float64); ok {
				return map[string]any{"users": data, "total_count": int(supplied)}, nil
			}
			total, err := count()
			if err != nil {
				return nil, err
			}
			return map[string]any{"users": data, "total_count": total}, nil
		}
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Clerk returned an invalid list_users response.")
}

func clerkUserFilterQuery(input map[string]any, extra ...string) url.Values {
	query := url.Values{}
	for _, name := range append([]string{"email_address", "phone_number", "username", "user_id", "external_id", "query"}, extra...) {
		value, ok := input[name]
		if !ok || value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			for _, item := range items {
				if text := providers.ProviderStringValue(item); text != "" {
					query.Add(name, text)
				}
			}
			continue
		}
		if text := providers.ProviderStringValue(value); text != "" {
			query.Set(name, text)
		}
	}

	return query
}

func clerkWithout(input map[string]any, name string) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if key != name {
			out[key] = value
		}
	}

	return out
}

// clerkCompact drops top-level nil entries for optional fields while preserving
// nested nulls, which Clerk uses to delete metadata keys.
func clerkCompact(body map[string]any) map[string]any {
	out := make(map[string]any, len(body))
	for key, value := range body {
		if value == nil {
			continue
		}
		out[key] = value
	}

	return out
}

func clerkErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		text = strings.TrimSpace(text)
		if len(text) > 200 {
			text = text[:200]
		}
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if first, ok := errors[0].(map[string]any); ok {
				for _, field := range []string{"long_message", "message", "code"} {
					if text, ok := first[field].(string); ok && strings.TrimSpace(text) != "" {
						return strings.TrimSpace(text)
					}
				}
			}
		}
		for _, field := range []string{"message", "error"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return fmt.Sprintf("Clerk request failed with HTTP %d.", status)
}

// clerkProxy forwards caller requests to the Clerk API with the stored key.
type clerkProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewClerkProxy() *clerkProxy {
	return &clerkProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Authorization", "Bearer " + apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
		baseURL: clerkAPIBaseURL,
	}
}

func (p *clerkProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Clerk", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": secret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Clerk Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
