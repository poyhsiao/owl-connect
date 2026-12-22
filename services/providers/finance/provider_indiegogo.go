package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

// indieGoGoExecutor implements the Indiegogo Public API actions.
type indieGoGoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIndieGoGoExecutor() *indieGoGoExecutor {
	return &indieGoGoExecutor{
		client:  &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		baseURL: "https://www.indiegogo.com",
	}
}

func (e *indieGoGoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path, key string
	switch req.ActionID {
	case "indiegogo.get_creator":
		path, key = "/api/public/creators/getCreator", "creator"
	case "indiegogo.list_active_crowdfunding_projects":
		path, key = "/api/public/projects/getActiveCrowdfundingProjects", "projects"
	case "indiegogo.get_crowdfunding_project":
		path, key = "/api/public/projects/getCrowdfundingProject", "project"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := e.baseURL + path
	if name := providers.ProviderOptionalString(req.Input, "urlName"); name != "" {
		target += "?" + url.Values{"urlName": {name}}.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, fmt.Sprintf("Indiegogo request failed with status %d", status))
	}

	var payload any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Indiegogo returned invalid JSON.")
		}
	}

	return map[string]any{key: payload}, nil
}
