package devtools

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
	moesifAPIBaseURL          = "https://api.moesif.com/v1"
	moesifDefaultOrganization = "~"
	moesifDefaultApp          = "~"
	moesifDefaultTake         = 20
)

type moesifExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMoesifExecutor() *moesifExecutor {
	return &moesifExecutor{client: http.DefaultClient, baseURL: moesifAPIBaseURL}
}

func (e *moesifExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Moesif", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path, query, err := moesifBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, moesifErrorMessage(payload)), secret)
	}

	field, err := moesifResultField(req.ActionID)
	if err != nil {
		return nil, err
	}
	if field == "workspace" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Moesif returned an invalid workspace response.")
		}
		return map[string]any{field: record}, nil
	}
	list, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Moesif returned an invalid %s response.", field)
	}
	items := make([]any, 0, len(list))
	for _, item := range list {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Moesif returned an invalid %s entry.", field)
		}
		if field == "apps" && providers.ProviderOptionalString(record, "name") == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Moesif returned an app without a name.")
		}
		items = append(items, record)
	}
	return map[string]any{field: items}, nil
}

func moesifBuildRequest(action string, input map[string]any) (string, url.Values, error) {
	orgID := moesifDefaultOrganization
	if value := providers.ProviderOptionalString(input, "organizationId"); value != "" {
		orgID = value
	}
	appID := moesifDefaultApp
	if value := providers.ProviderOptionalString(input, "appId"); value != "" {
		appID = value
	}
	query := url.Values{}
	query.Set("app_id", appID)

	take := moesifDefaultTake
	if n, ok, err := providers.ProviderOptionalInt(input, "take"); err != nil {
		return "", nil, err
	} else if ok {
		take = n
	}

	prefix := "/" + providers.JSEncode(orgID)
	switch action {
	case "moesif.list_apps":
		query.Set("take", strconv.Itoa(take))
		if before := providers.ProviderOptionalString(input, "beforeId"); before != "" {
			query.Set("before_id", before)
		}
		return prefix + "/apps", query, nil
	case "moesif.list_workspaces":
		access, err := moesifStringList(input, "access", true)
		if err != nil {
			return "", nil, err
		}
		query.Set("take", strconv.Itoa(take))
		if before := providers.ProviderOptionalString(input, "beforeId"); before != "" {
			query.Set("before_id", before)
		}
		for _, value := range access {
			query.Add("access", value)
		}
		return prefix + "/workspaces", query, nil
	case "moesif.get_workspace":
		id, err := providers.ProviderInputString(input, "workspaceId")
		if err != nil {
			return "", nil, err
		}
		return prefix + "/workspaces/" + providers.JSEncode(id), query, nil
	case "moesif.list_workspace_templates":
		return prefix + "/workspaces/templates", query, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func moesifResultField(action string) (string, error) {
	switch action {
	case "moesif.list_apps":
		return "apps", nil
	case "moesif.list_workspaces":
		return "workspaces", nil
	case "moesif.get_workspace":
		return "workspace", nil
	case "moesif.list_workspace_templates":
		return "templates", nil
	default:
		return "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func moesifStringList(input map[string]any, key string, required bool) ([]string, error) {
	value, exists := input[key]
	if !exists || value == nil {
		if required {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string array.", key)
		}
		return nil, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string array.", key)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		text := providers.ProviderStringValue(item)
		if text != "" {
			out = append(out, text)
		}
	}
	if required && len(out) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must include at least one value.", key)
	}
	return out, nil
}

func moesifErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message := providers.ProviderOptionalString(record, key); message != "" {
			return strings.TrimSpace(message)
		}
	}
	return ""
}
