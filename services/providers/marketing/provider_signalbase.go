package marketing

import (
	"context"
	"math"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const signalbaseAPIBaseURL = "https://www.trysignalbase.com/api/v2"

type signalbaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSignalbaseExecutor() *signalbaseExecutor {
	return &signalbaseExecutor{client: http.DefaultClient, baseURL: signalbaseAPIBaseURL}
}

var signalbaseRoutes = map[string]providers.RESTRoute{
	"signalbase.list_companies":           {Method: http.MethodGet, Path: "/companies", ForwardQuery: true},
	"signalbase.list_funding_signals":     {Method: http.MethodGet, Path: "/signals/funding", ForwardQuery: true},
	"signalbase.list_acquisition_signals": {Method: http.MethodGet, Path: "/signals/acquisitions", ForwardQuery: true},
	"signalbase.list_hiring_signals":      {Method: http.MethodGet, Path: "/signals/hiring", ForwardQuery: true},
	"signalbase.list_job_change_signals":  {Method: http.MethodGet, Path: "/signals/job-changes", ForwardQuery: true},
	"signalbase.list_investors":           {Method: http.MethodGet, Path: "/signals/investors", ForwardQuery: true},
}

func (e *signalbaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Signalbase",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes:  signalbaseRoutes,
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			query := map[string]any{}
			for key, value := range input {
				switch typed := value.(type) {
				case string:
					if typed != "" {
						query[key] = typed
					}
				case float64:
					if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
						query[key] = typed
					}
				case int:
					query[key] = typed
				}
			}
			return query, nil
		},
		Message: func(payload any, status int) string {
			return providers.ProviderErrorMessage(payload)
		},
	}, req)
}
