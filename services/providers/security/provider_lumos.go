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

const (
	lumosDefaultBaseURL = "https://api.lumos.com"
	lumosDefaultPage    = 1
	lumosDefaultSize    = 50
)

// lumosExecutor implements Lumos appstore app and access-request actions.
type lumosExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLumosExecutor() *lumosExecutor {
	return &lumosExecutor{client: http.DefaultClient, baseURL: lumosDefaultBaseURL}
}

func (e *lumosExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Lumos", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path, query, paged, err := lumosRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, lumosErrorMessage(raw, status)), secret)
	}

	object, err := providers.ProviderJSONObject(raw, "Lumos")
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "lumos.get_appstore_app":
		return map[string]any{"app": object}, nil
	case "lumos.get_access_request":
		return map[string]any{"accessRequest": object}, nil
	}
	items := lumosPageItems(object)
	out := map[string]any{
		"page":  lumosInteger(object["page"], lumosDefaultPage),
		"size":  lumosInteger(object["size"], lumosDefaultSize),
		"total": lumosPageTotal(object),
		"raw":   object,
	}
	if paged == "apps" {
		out["apps"] = items
	} else {
		out["accessRequests"] = items
	}

	return out, nil
}

func lumosRequestSpec(action string, input map[string]any) (string, url.Values, string, error) {
	query := url.Values{}
	switch action {
	case "lumos.list_appstore_apps":
		lumosAppendQuery(query, input, []string{"app_id", "name_search", "exact_match", "all_visibilities", "expand", "page", "size"})
		lumosPaginationDefaults(query)
		return "/appstore/apps", query, "apps", nil
	case "lumos.get_appstore_app":
		id, err := providers.ProviderInputString(input, "app_id")
		if err != nil {
			return "", nil, "", err
		}
		lumosAppendQuery(query, input, []string{"expand"})
		return "/appstore/apps/" + providers.JSEncode(id), query, "", nil
	case "lumos.list_access_requests":
		lumosAppendQuery(query, input, []string{"target_user_id", "requester_user_id", "user_id", "statuses", "sort", "expand", "page", "size"})
		lumosPaginationDefaults(query)
		if sort := providers.ProviderOptionalString(input, "sort"); sort != "" && sort != "ASC" && sort != "DESC" {
			return "", nil, "", contract.Errorf(contract.ErrInvalidInput, "sort must be ASC or DESC.")
		}
		return "/appstore/access_requests", query, "accessRequests", nil
	case "lumos.get_access_request":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", nil, "", err
		}
		lumosAppendQuery(query, input, []string{"expand"})
		return "/appstore/access_requests/" + providers.JSEncode(id), query, "", nil
	default:
		return "", nil, "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func lumosAppendQuery(query url.Values, input map[string]any, keys []string) {
	for _, key := range keys {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			for _, item := range items {
				query.Add(key, lumosScalar(item))
			}
			continue
		}
		text := lumosScalar(value)
		if text != "" {
			query.Set(key, text)
		}
	}
}

func lumosScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

func lumosPaginationDefaults(query url.Values) {
	if !query.Has("page") {
		query.Set("page", strconv.Itoa(lumosDefaultPage))
	}
	if !query.Has("size") {
		query.Set("size", strconv.Itoa(lumosDefaultSize))
	}
}

func lumosPageItems(object map[string]any) []any {
	for _, key := range []string{"items", "data", "results"} {
		if items, ok := object[key].([]any); ok {
			return items
		}
	}

	return []any{}
}

func lumosPageTotal(object map[string]any) any {
	for _, key := range []string{"total", "total_items", "count"} {
		if value, ok := object[key].(float64); ok && value == float64(int(value)) {
			return int(value)
		}
	}

	return nil
}

func lumosInteger(value any, fallback int) int {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return fallback
	}

	return int(number)
}

func lumosErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Lumos")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"detail", "message", "error"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return http.StatusText(status)
}
