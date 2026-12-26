package productivity

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const workpathAPIBaseURL = "https://connect.workpath.com/api/v3"

type workpathExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWorkpathExecutor() *workpathExecutor {
	return &workpathExecutor{client: http.DefaultClient, baseURL: workpathAPIBaseURL}
}

var workpathRoutes = map[string]providers.RESTRoute{
	"workpath.list_goals": {
		Method: http.MethodGet, Path: "/goals", Query: []string{"page"},
	},
	"workpath.get_goal": {
		Method: http.MethodGet, Path: "/goals/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"},
	},
	"workpath.list_goal_key_results": {
		Method: http.MethodGet, Path: "/goals/{goalId}/key_results",
		Required: []string{"goalId"}, PathParams: map[string]string{"goalId": "goalId"},
	},
	"workpath.get_goal_key_result": {
		Method: http.MethodGet, Path: "/key_results/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"},
	},
	"workpath.list_users": {
		Method: http.MethodGet, Path: "/users", Query: []string{"page"},
	},
	"workpath.get_user": {
		Method: http.MethodGet, Path: "/users/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"},
	},
	"workpath.list_teams": {
		Method: http.MethodGet, Path: "/teams", Query: []string{"page"},
	},
	"workpath.get_team": {
		Method: http.MethodGet, Path: "/teams/{id}",
		Required: []string{"id"}, PathParams: map[string]string{"id": "id"},
	},
}

func (e *workpathExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Workpath",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes:  workpathRoutes,
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "workpath.list_goals":
				if err := workpathValidatePage(input); err != nil {
					return err
				}
				start := providers.ProviderOptionalString(input, "startDate")
				end := providers.ProviderOptionalString(input, "endDate")
				if (start == "") != (end == "") {
					return contract.Errorf(contract.ErrInvalidInput, "startDate and endDate must be provided together.")
				}
			case "workpath.list_users", "workpath.list_teams":
				return workpathValidatePage(input)
			case "workpath.get_goal", "workpath.get_goal_key_result", "workpath.get_user", "workpath.get_team":
				return workpathPositiveInt(input, "id")
			case "workpath.list_goal_key_results":
				return workpathPositiveInt(input, "goalId")
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action != "workpath.list_goals" {
				return nil
			}
			extra := map[string]string{}
			if start := providers.ProviderOptionalString(input, "startDate"); start != "" {
				extra["start_date"] = start
				extra["end_date"] = providers.ProviderOptionalString(input, "endDate")
			}
			return extra
		},
		Message: func(payload any, _ int) string {
			return providers.ProviderErrorMessage(payload)
		},
		Transform: workpathTransform,
	}, req)
}

func workpathValidatePage(input map[string]any) error {
	value, ok, err := providers.ProviderOptionalInt(input, "page")
	if err != nil {
		return err
	}
	if ok && value < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
	}
	return nil
}

func workpathPositiveInt(input map[string]any, name string) error {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return err
	}
	if !ok || value < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return nil
}

func workpathPagination(headers http.Header) map[string]any {
	return map[string]any{
		"page":      workpathHeaderInt(headers, "Pagination-Page"),
		"limit":     workpathHeaderInt(headers, "Pagination-Limit"),
		"pageCount": workpathHeaderInt(headers, "Pagination-Page-Count"),
		"itemCount": workpathHeaderInt(headers, "Pagination-Item-Count"),
		"nextPage":  workpathHeaderString(headers, "Pagination-Next-Page"),
		"link":      workpathHeaderString(headers, "Link"),
	}
}

func workpathHeaderString(headers http.Header, name string) any {
	if value := headers.Get(name); value != "" {
		return value
	}
	return nil
}

func workpathHeaderInt(headers http.Header, name string) any {
	value := headers.Get(name)
	if value == "" {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}
	return parsed
}

func workpathTransform(action string, payload any, headers http.Header, _ map[string]any) (any, error) {
	switch action {
	case "workpath.list_goals", "workpath.list_users", "workpath.list_teams":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Workpath returned an invalid list payload.")
		}
		key := "goals"
		if action == "workpath.list_users" {
			key = "users"
		} else if action == "workpath.list_teams" {
			key = "teams"
		}
		return map[string]any{key: items, "pagination": workpathPagination(headers)}, nil
	case "workpath.list_goal_key_results":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Workpath returned an invalid key results payload.")
		}
		return map[string]any{"keyResults": items}, nil
	case "workpath.get_goal":
		return map[string]any{"goal": payload}, nil
	case "workpath.get_goal_key_result":
		return map[string]any{"keyResult": payload}, nil
	case "workpath.get_user":
		return map[string]any{"user": payload}, nil
	case "workpath.get_team":
		return map[string]any{"team": payload}, nil
	}
	return payload, nil
}
