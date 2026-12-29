package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const genpageBaseURL = "https://backend.genpage.ai"

type genpageRoute struct {
	method    string
	path      string
	outputKey string
}

var genpageRoutes = map[string]genpageRoute{
	"genpage.list_workspaces":               {http.MethodGet, "/api/external/v1/workspaces/get-list", "workspaces"},
	"genpage.list_workspace_variables":      {http.MethodGet, "/api/external/v1/workspaces/get-variable-list", "variables"},
	"genpage.get_credit_balance":            {http.MethodGet, "/api/external/v1/account/credits", "result"},
	"genpage.list_campaigns":                {http.MethodGet, "/api/external/v1/campaigns/get-list", "campaigns"},
	"genpage.create_campaign":               {http.MethodPost, "/api/external/v1/campaigns/create", "result"},
	"genpage.get_campaign_analytics":        {http.MethodGet, "/api/external/v1/campaigns/analytics", "result"},
	"genpage.list_audiences":                {http.MethodGet, "/api/external/v1/audiences/get-list", "audiences"},
	"genpage.create_audience":               {http.MethodPost, "/api/external/v1/audiences/create", "result"},
	"genpage.add_audience_leads":            {http.MethodPost, "/api/external/v1/audiences/add-leads", "result"},
	"genpage.remove_audience_leads":         {http.MethodPost, "/api/external/v1/audiences/remove-leads", "result"},
	"genpage.link_audience_to_campaign":     {http.MethodPost, "/api/external/v1/audiences/link-to-campaign", "result"},
	"genpage.unlink_audience_from_campaign": {http.MethodPost, "/api/external/v1/audiences/unlink-from-campaign", "result"},
	"genpage.delete_audience":               {http.MethodPost, "/api/external/v1/audiences/delete", "result"},
}

type genpageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGenpageExecutor() *genpageExecutor {
	return &genpageExecutor{client: http.DefaultClient, baseURL: genpageBaseURL}
}

func (e *genpageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ResolveAPIKey(req.Credentials, "GenPage", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	secret := apiKey.HeaderValue
	route, ok := genpageRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by genpage.", req.ActionID)
	}
	if req.ActionID == "genpage.create_audience" || req.ActionID == "genpage.create_campaign" || req.ActionID == "genpage.get_campaign_analytics" {
		if _, ok, err := providers.ProviderOptionalInt(req.Input, "workspace_id"); err != nil {
			return nil, err
		} else if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "workspace_id must be an integer.")
		}
		if req.ActionID == "genpage.create_audience" {
			if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
				return nil, err
			}
		}
	}
	requestURL := e.baseURL + route.path
	var body any
	if route.method == http.MethodGet {
		query := url.Values{}
		for key, value := range req.Input {
			switch typed := value.(type) {
			case nil:
			case string:
				query.Set(key, typed)
			case float64:
				query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
			case bool:
				query.Set(key, strconv.FormatBool(typed))
			case []any:
				parts := make([]string, 0, len(typed))
				for _, item := range typed {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			}
		}
		if len(query) > 0 {
			requestURL += "?" + query.Encode()
		}
	} else {
		body = req.Input
	}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": secret,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: route.method, URL: requestURL, Headers: headers, Body: body})
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, secret), strings.TrimPrefix(secret, "Bearer "))
	}
	if err != nil {
		return nil, redact(err)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, redact(decodeErr)
	}
	if status < 200 || status >= 300 {
		return nil, redact(genpageError(status, payload))
	}
	if route.outputKey == "result" {
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "GenPage response is not an object")
		}
		return map[string]any{"result": object}, nil
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "GenPage response is not an array")
	}
	return map[string]any{route.outputKey: items}, nil
}

func genpageError(status int, payload any) error {
	message := "GenPage request failed"
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"detail", "message"} {
			if text, ok := object[key].(string); ok && text != "" {
				message = text
			}
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
