package marketing

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const tradebeeBaseURL = "https://platform.tradew.com/openapis"

type tradebeeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTradebeeExecutor() *tradebeeExecutor {
	return &tradebeeExecutor{client: http.DefaultClient, baseURL: tradebeeBaseURL}
}

func (e *tradebeeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	switch req.ActionID {
	case "tradebee.list_languages":
		path = "/languages"
	case "tradebee.list_products":
		path = "/products/read"
	case "tradebee.list_product_groups":
		path = "/productsgroup/read"
	case "tradebee.list_blogs":
		path = "/blog/read"
	case "tradebee.list_blog_groups":
		path = "/bloggroup/read"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec := providers.RESTSpec{
		Label:   "Tradebee",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			switch action {
			case "tradebee.list_products", "tradebee.list_blogs", "tradebee.list_blog_groups":
				pagination := map[string]any{"current_page": 1, "page_size": 5}
				if existing, ok := input["pagination"].(map[string]any); ok {
					if value := existing["current_page"]; value != nil {
						pagination["current_page"] = value
					}
					if value := existing["page_size"]; value != nil {
						pagination["page_size"] = value
					}
				}
				out["pagination"] = pagination
			}
			return out, nil
		},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				if msg, ok := record["msg"].(string); ok && msg != "" {
					return msg
				}
			}
			return "Tradebee request failed with HTTP " + http.StatusText(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok || record["status"] != true {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tradebee returned an unsuccessful response.")
			}
			data, ok := record["data"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tradebee response data must be an object.")
			}
			return data, nil
		},
		Routes: map[string]providers.RESTRoute{
			req.ActionID: {Method: http.MethodPost, Path: path, ForwardInput: true},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
