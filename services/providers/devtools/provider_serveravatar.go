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

const serveravatarBaseURL = "https://api.serveravatar.com"

type serveravatarExecutor struct {
	client  *http.Client
	baseURL string
}

func NewServeravatarExecutor() *serveravatarExecutor {
	return &serveravatarExecutor{client: http.DefaultClient, baseURL: serveravatarBaseURL}
}

type serveravatarRoute struct {
	path        string
	orgRequired bool
	query       []string
	pagination  bool
}

var serveravatarRoutes = map[string]serveravatarRoute{
	"serveravatar.list_organizations": {path: "/organizations"},
	"serveravatar.get_organization":   {path: "/organizations/", orgRequired: true},
	"serveravatar.list_servers":       {path: "/organizations/", orgRequired: true, query: []string{"page"}, pagination: true},
	"serveravatar.list_applications":  {path: "/organizations/", orgRequired: true, query: []string{"page"}},
	"serveravatar.list_databases":     {path: "/organizations/", orgRequired: true, query: []string{"page", "search"}, pagination: true},
}

func (e *serveravatarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := serveravatarRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ServerAvatar", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.orgRequired {
		orgID, err := serveravatarPositiveInt(input, "organizationId")
		if err != nil {
			return nil, err
		}
		path += strconv.Itoa(orgID)
		switch req.ActionID {
		case "serveravatar.list_servers":
			path += "/servers"
		case "serveravatar.list_applications":
			path += "/applications"
		case "serveravatar.list_databases":
			path += "/databases"
		}
	}
	query := url.Values{}
	if route.pagination {
		query.Set("pagination", "1")
	}
	for _, key := range route.query {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		if key == "page" {
			n, err := serveravatarPositiveInt(input, "page")
			if err != nil {
				return nil, err
			}
			query.Set("page", strconv.Itoa(n))
			continue
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(serveravatarStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ServerAvatar returned an invalid JSON payload."), secret)
	}
	return record, nil
}

func serveravatarPositiveInt(input map[string]any, name string) (int, error) {
	n, ok := providers.ProviderInteger(input[name])
	if !ok || n <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return n, nil
}

func serveravatarStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
