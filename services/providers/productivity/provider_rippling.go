package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const ripplingBaseURL = "https://rest.ripplingapis.com"

type ripplingExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRipplingExecutor() *ripplingExecutor {
	return &ripplingExecutor{client: http.DefaultClient, baseURL: ripplingBaseURL}
}

func (e *ripplingExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Rippling",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}

			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			if action == "rippling.get_worker" {
				_, err := providers.ProviderInputString(input, "id")
				return err
			}

			return nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Rippling response must be an object.")
			}
			if action == "rippling.get_worker" {
				return record, nil
			}
			results, ok := record["results"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Rippling list response missing results.")
			}
			for _, item := range results {
				if _, ok := item.(map[string]any); !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Rippling list response result must be an object.")
				}
			}
			out := map[string]any{"results": results}
			if meta, ok := record["__meta"].(map[string]any); ok {
				out["__meta"] = meta
			}
			if link, ok := record["next_link"].(string); ok {
				out["next_link"] = link
			}

			return out, nil
		},
		Routes: map[string]providers.RESTRoute{
			"rippling.list_companies":   {Path: "/companies/", Query: []string{"expand", "order_by", "cursor"}},
			"rippling.list_workers":     {Path: "/workers/", Query: []string{"filter", "expand", "order_by", "cursor"}},
			"rippling.get_worker":       {Path: "/workers/{id}/", PathParams: map[string]string{"id": "id"}, Query: []string{"expand"}},
			"rippling.list_departments": {Path: "/departments/", Query: []string{"expand", "order_by", "cursor"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
