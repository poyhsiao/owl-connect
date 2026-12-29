package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const modjoAPIBaseURL = "https://api.modjo.ai/v2"

type modjoAiRoute struct {
	method    string
	path      string
	pathKey   string
	numericID bool
	queryKeys []string
}

var modjoAiRoutes = map[string]modjoAiRoute{
	"modjo_ai.list_users":          {http.MethodGet, "/users", "", false, []string{"page", "size", "email"}},
	"modjo_ai.get_user":            {http.MethodGet, "/users/{id}", "id", true, nil},
	"modjo_ai.list_teams":          {http.MethodGet, "/teams", "", false, []string{"page", "size", "name"}},
	"modjo_ai.get_team":            {http.MethodGet, "/teams/{id}", "id", true, nil},
	"modjo_ai.list_team_members":   {http.MethodGet, "/teams/{id}/members", "id", true, []string{"page", "size"}},
	"modjo_ai.list_accounts":       {http.MethodGet, "/accounts", "", false, []string{"page", "size", "name"}},
	"modjo_ai.get_account":         {http.MethodGet, "/accounts/{id}", "id", true, nil},
	"modjo_ai.list_contacts":       {http.MethodGet, "/contacts", "", false, []string{"page", "size", "name"}},
	"modjo_ai.get_contact":         {http.MethodGet, "/contacts/{id}", "id", true, nil},
	"modjo_ai.list_deals":          {http.MethodGet, "/deals", "", false, []string{"page", "size", "name", "account_id", "status"}},
	"modjo_ai.get_deal_summary":    {http.MethodGet, "/deals/{id}/summary", "id", true, nil},
	"modjo_ai.list_calls":          {http.MethodGet, "/calls", "", false, []string{"page", "size", "expand", "from", "to", "user_id", "deal_id", "account_id"}},
	"modjo_ai.get_call":            {http.MethodGet, "/calls/{id}", "id", false, []string{"expand"}},
	"modjo_ai.get_call_transcript": {http.MethodGet, "/calls/{id}/transcript", "id", false, nil},
	"modjo_ai.list_call_notes":     {http.MethodGet, "/calls/{id}/notes", "id", false, nil},
	"modjo_ai.list_call_summaries": {http.MethodGet, "/calls/{id}/summaries", "id", false, nil},
	"modjo_ai.get_call_next_steps": {http.MethodGet, "/calls/{id}/next-steps", "id", false, nil},
	"modjo_ai.list_call_tags":      {http.MethodGet, "/calls/{id}/tags", "id", false, nil},
	"modjo_ai.list_tags":           {http.MethodGet, "/tags", "", false, []string{"page", "size"}},
	"modjo_ai.list_topics":         {http.MethodGet, "/topics", "", false, []string{"page", "size"}},
}

type modjoAiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewModjoAiExecutor() *modjoAiExecutor {
	return &modjoAiExecutor{client: http.DefaultClient, baseURL: modjoAPIBaseURL}
}

func (e *modjoAiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Modjo AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	route, ok := modjoAiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	path := route.path
	if route.pathKey != "" {
		id := providers.ProviderStringValue(req.Input[route.pathKey])
		if id == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", route.pathKey)
		}
		if route.numericID {
			n, err := strconv.Atoi(id)
			if err != nil || n <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", route.pathKey)
			}
		}
		path = strings.Replace(path, "{id}", providers.JSEncode(id), 1)
	}
	query := url.Values{}
	for _, key := range route.queryKeys {
		if value, exists := req.Input[key]; exists && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}

	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  route.method,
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, modjoAiErrorMessage(payload)), secret)
	}
	return payload, nil
}

func modjoAiErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message := providers.ProviderOptionalString(record, key); message != "" {
			return message
		}
	}
	return ""
}
