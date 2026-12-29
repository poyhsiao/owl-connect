package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const northflankAPIBaseURL = "https://api.northflank.com"

type northflankExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNorthflankExecutor() *northflankExecutor {
	return &northflankExecutor{client: http.DefaultClient, baseURL: northflankAPIBaseURL}
}

var northflankActionNames = map[string]bool{
	"northflank.list_projects": true,
	"northflank.get_project":   true,
	"northflank.list_services": true,
	"northflank.get_service":   true,
}

func (e *northflankExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !northflankActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Northflank", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := "/v1/projects"
	query := url.Values{}
	switch req.ActionID {
	case "northflank.list_projects":
		northflankPagination(query, req.Input)
	case "northflank.get_project":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(projectID)
	case "northflank.list_services":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(projectID) + "/services"
		northflankPagination(query, req.Input)
	case "northflank.get_service":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		serviceID, err := providers.ProviderInputString(req.Input, "serviceId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(projectID) + "/services/" + providers.JSEncode(serviceID)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json", "content-type": "application/json"},
	}

	return providers.ProviderRequestJSON(ctx, e.client, call, secret)
}

func northflankPagination(query url.Values, input map[string]any) {
	for _, name := range []string{"per_page", "page"} {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err == nil && ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
		query.Set("cursor", cursor)
	}
}
