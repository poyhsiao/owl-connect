package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const ngrokAPIBaseURL = "https://api.ngrok.com"

type ngrokExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNgrokExecutor() *ngrokExecutor {
	return &ngrokExecutor{client: http.DefaultClient, baseURL: ngrokAPIBaseURL}
}

var ngrokActionNames = map[string]bool{
	"ngrok.list_endpoints":        true,
	"ngrok.get_endpoint":          true,
	"ngrok.list_tunnels":          true,
	"ngrok.list_tunnel_sessions":  true,
	"ngrok.list_reserved_domains": true,
	"ngrok.get_reserved_domain":   true,
}

func (e *ngrokExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !ngrokActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ngrok", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "ngrok.list_endpoints":
		path = "/endpoints"
		ngrokListQuery(query, req.Input, true)
	case "ngrok.get_endpoint":
		id, err := providers.ProviderInputString(req.Input, "endpoint_id")
		if err != nil {
			return nil, err
		}
		path = "/endpoints/" + providers.JSEncode(id)
	case "ngrok.list_tunnels":
		path = "/tunnels"
		ngrokListQuery(query, req.Input, false)
	case "ngrok.list_tunnel_sessions":
		path = "/tunnel_sessions"
		ngrokListQuery(query, req.Input, true)
	case "ngrok.list_reserved_domains":
		path = "/reserved_domains"
		ngrokListQuery(query, req.Input, true)
	case "ngrok.get_reserved_domain":
		id, err := providers.ProviderInputString(req.Input, "reserved_domain_id")
		if err != nil {
			return nil, err
		}
		path = "/reserved_domains/" + providers.JSEncode(id)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json", "ngrok-version": "2"},
	}

	return providers.ProviderRequestJSON(ctx, e.client, call, secret)
}

func ngrokListQuery(query url.Values, input map[string]any, includeFilter bool) {
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if before := providers.ProviderOptionalString(input, "before_id"); before != "" {
		query.Set("before_id", before)
	}
	if includeFilter {
		if filter := providers.ProviderOptionalString(input, "filter"); filter != "" {
			query.Set("filter", filter)
		}
	}
}
