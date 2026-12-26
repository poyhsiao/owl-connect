package security

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lucidScimDefaultBaseURL = "https://users.lucid.app/scim/v2"

// lucidScimExecutor implements Lucid SCIM user, group, and config read actions.
type lucidScimExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLucidScimExecutor() *lucidScimExecutor {
	return &lucidScimExecutor{client: http.DefaultClient, baseURL: lucidScimDefaultBaseURL}
}

func (e *lucidScimExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Lucid SCIM", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path, query, err := lucidScimRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/scim+json, application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, lucidScimErrorMessage(raw, status)), secret)
	}

	object, err := providers.ProviderJSONObject(raw, "Lucid SCIM")
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "lucid_scim.get_service_provider_config":
		return map[string]any{"config": object}, nil
	case "lucid_scim.get_user":
		return map[string]any{"user": object}, nil
	case "lucid_scim.get_group":
		return map[string]any{"group": object}, nil
	}
	resources, _ := object["Resources"].([]any)
	out := map[string]any{
		"raw":          object,
		"schemas":      lucidScimStringList(object["schemas"]),
		"totalResults": lucidScimInteger(object["totalResults"], len(resources)),
		"startIndex":   lucidScimInteger(object["startIndex"], 1),
		"itemsPerPage": lucidScimInteger(object["itemsPerPage"], len(resources)),
	}
	if req.ActionID == "lucid_scim.list_users" {
		out["users"] = resources
	} else {
		out["groups"] = resources
	}

	return out, nil
}

func lucidScimRequestSpec(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "lucid_scim.get_service_provider_config":
		return "/ServiceProviderConfig", query, nil
	case "lucid_scim.list_users", "lucid_scim.list_groups":
		lucidScimAppendAttributes(query, input)
		for _, key := range []string{"startIndex", "count"} {
			value, ok, err := providers.ProviderOptionalInt(input, key)
			if err != nil {
				return "", nil, err
			}
			if ok {
				if value < 0 {
					return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be non-negative.", key)
				}
				query.Set(key, strconv.Itoa(value))
			}
		}
		if filter := providers.ProviderOptionalString(input, "filter"); filter != "" {
			query.Set("filter", filter)
		}
		if action == "lucid_scim.list_users" {
			return "/Users", query, nil
		}
		return "/Groups", query, nil
	case "lucid_scim.get_user", "lucid_scim.get_group":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", nil, err
		}
		lucidScimAppendAttributes(query, input)
		if action == "lucid_scim.get_user" {
			return "/Users/" + providers.JSEncode(id), query, nil
		}
		return "/Groups/" + providers.JSEncode(id), query, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func lucidScimAppendAttributes(query url.Values, input map[string]any) {
	for _, key := range []string{"attributes", "excludedAttributes"} {
		if list := lucidScimStringList(input[key]); len(list) > 0 {
			query.Set(key, strings.Join(list, ","))
		}
	}
}

func lucidScimStringList(value any) []string {
	items, _ := value.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			out = append(out, text)
		}
	}

	return out
}

func lucidScimInteger(value any, fallback int) int {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return fallback
	}

	return int(number)
}

func lucidScimErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Lucid SCIM")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"detail", "message", "error", "error_description"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return http.StatusText(status)
}
