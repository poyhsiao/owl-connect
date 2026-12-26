package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const tavilyBaseURL = "https://api.tavily.com"

type tavilyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTavilyExecutor() *tavilyExecutor {
	return &tavilyExecutor{client: http.DefaultClient, baseURL: tavilyBaseURL}
}

func (e *tavilyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Tavily",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"content-type": "application/json"},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "Tavily request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "tavily.get_research":
				_, err := providers.ProviderInputString(input, "request_id")
				return err
			case "tavily.search":
				_, err := providers.ProviderInputString(input, "query")
				return err
			case "tavily.extract":
				if _, ok, err := providers.ProviderStringList(input, "urls"); err != nil {
					return err
				} else if !ok {
					return contract.Errorf(contract.ErrInvalidInput, "urls must be an array of strings.")
				}
			case "tavily.map", "tavily.crawl":
				_, err := providers.ProviderInputString(input, "url")
				return err
			case "tavily.create_research":
				_, err := providers.ProviderInputString(input, "input")
				return err
			}
			return nil
		},
		Routes: map[string]providers.RESTRoute{
			"tavily.search":          {Method: http.MethodPost, Path: "/search", ForwardInput: true},
			"tavily.extract":         {Method: http.MethodPost, Path: "/extract", ForwardInput: true},
			"tavily.map":             {Method: http.MethodPost, Path: "/map", ForwardInput: true},
			"tavily.crawl":           {Method: http.MethodPost, Path: "/crawl", ForwardInput: true},
			"tavily.create_research": {Method: http.MethodPost, Path: "/research", ForwardInput: true},
			"tavily.get_research":    {Path: "/research/{request_id}", PathParams: map[string]string{"request_id": "request_id"}},
			"tavily.get_usage":       {Path: "/usage"},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}
