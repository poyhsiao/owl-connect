package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const talenoxBaseURL = "https://api.talenox.com/api/v2"

type talenoxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTalenoxExecutor() *talenoxExecutor {
	return &talenoxExecutor{client: http.DefaultClient, baseURL: talenoxBaseURL}
}

type talenoxRoute struct {
	path    string
	listKey string
	itemKey string
	id      bool
}

var talenoxRoutes = map[string]talenoxRoute{
	"talenox.list_company_settings": {path: "/company_settings", itemKey: "companySettings"},
	"talenox.list_branches":         {path: "/branches", listKey: "branches"},
	"talenox.get_branch":            {path: "/branches/{id}", itemKey: "branch", id: true},
	"talenox.list_employees":        {path: "/employees", listKey: "employees"},
	"talenox.get_employee":          {path: "/employees/{id}", itemKey: "employee", id: true},
	"talenox.list_working_days":     {path: "/working_days", listKey: "workingDays"},
	"talenox.get_working_day":       {path: "/working_days/{id}", itemKey: "workingDay", id: true},
	"talenox.list_working_hours":    {path: "/working_hours", listKey: "workingHours"},
	"talenox.get_working_hour":      {path: "/working_hours/{id}", itemKey: "workingHour", id: true},
}

func (e *talenoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := talenoxRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec := providers.RESTSpec{
		Label:   "Talenox",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "Talenox request failed with HTTP " + http.StatusText(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusUnauthorized {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(_ string, input map[string]any) error {
			if route.id {
				_, err := providers.ProviderRequiredInt(input, "id")
				return err
			}
			return nil
		},
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			if route.listKey != "" {
				items, ok := payload.([]any)
				if !ok {
					if record, ok := payload.(map[string]any); ok {
						if nested, ok := record[route.listKey].([]any); ok {
							items = nested
						}
					}
				}
				if items == nil {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Talenox %s response must be an array.", route.listKey)
				}
				objects := make([]any, 0, len(items))
				for _, item := range items {
					if _, ok := item.(map[string]any); !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "Talenox %s item must be an object.", route.listKey)
					}
					objects = append(objects, item)
				}
				return map[string]any{route.listKey: objects}, nil
			}
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Talenox %s response must be an object.", route.itemKey)
			}
			return map[string]any{route.itemKey: record}, nil
		},
		Routes: map[string]providers.RESTRoute{},
	}
	for id, r := range talenoxRoutes {
		route := providers.RESTRoute{Path: r.path}
		if r.id {
			route.PathParams = map[string]string{"id": "id"}
		}
		spec.Routes[id] = route
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}
