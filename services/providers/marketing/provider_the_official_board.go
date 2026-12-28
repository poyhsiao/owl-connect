package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const theOfficialBoardBaseURL = "https://rest.theofficialboard.com/rest"

type theOfficialBoardExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTheOfficialBoardExecutor() *theOfficialBoardExecutor {
	return &theOfficialBoardExecutor{client: http.DefaultClient, baseURL: theOfficialBoardBaseURL}
}

func (e *theOfficialBoardExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "The Official Board",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("token", ""),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			if action == "the_official_board.find_executive" && input["email"] == nil && input["linkedin"] == nil {
				return contract.Errorf(contract.ErrInvalidInput, "find_executive requires email or linkedin.")
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			mapping := map[string]map[string]string{
				"the_official_board.search_companies":           {"companyName": "companyName", "amount": "amount"},
				"the_official_board.get_company_org_chart":      {"id": "id"},
				"the_official_board.search_executives":          {"name": "name", "amount": "amount"},
				"the_official_board.find_executive":             {"email": "email", "linkedin": "linkedin"},
				"the_official_board.get_executive_biography":    {"bioId": "bioID"},
				"the_official_board.list_direct_colleagues":     {"bioId": "bioID"},
				"the_official_board.list_recent_org_chart_news": {"id": "id"},
				"the_official_board.list_watchlist_changes":     {"amount": "amount", "page": "page"},
			}[action]
			query := map[string]string{}
			for src, dst := range mapping {
				if value := input[src]; value != nil {
					query[dst] = strings.TrimSpace(providers.ProviderQueryString(value))
				}
			}
			return query
		},
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			return map[string]any{"result": payload}, nil
		},
		Routes: map[string]providers.RESTRoute{
			"the_official_board.search_companies":           {Path: "/company/search"},
			"the_official_board.get_company_org_chart":      {Path: "/company/orgchart"},
			"the_official_board.search_executives":          {Path: "/executive/search"},
			"the_official_board.find_executive":             {Path: "/executive/exact-search"},
			"the_official_board.get_executive_biography":    {Path: "/executive/biography"},
			"the_official_board.list_direct_colleagues":     {Path: "/executive/direct-colleagues"},
			"the_official_board.list_recent_org_chart_news": {Path: "/orgchart/recent-news"},
			"the_official_board.list_watchlist_changes":     {Path: "/orgchart/watch"},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
