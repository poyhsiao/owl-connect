package finance

import (
	"context"
	"fmt"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const eastmoneyBaseURL = "https://mkapi2.dfcfs.com/finskillshub"

var eastmoneyRoutes = map[string]string{
	"eastmoney_miaoxiang.query_financial_data": "/api/claw/query",
	"eastmoney_miaoxiang.search_news":          "/api/claw/news-search",
	"eastmoney_miaoxiang.screen_stocks":        "/api/claw/stock-screen",
}

// EastmoneyMiaoxiangExecutor implements Eastmoney Miaoxiang financial query,
// news search and stock screening actions.
type EastmoneyMiaoxiangExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewEastmoneyMiaoxiangExecutor() *EastmoneyMiaoxiangExecutor {
	return &EastmoneyMiaoxiangExecutor{}
}

func (e *EastmoneyMiaoxiangExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return eastmoneyBaseURL
}

func (e *EastmoneyMiaoxiangExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *EastmoneyMiaoxiangExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := eastmoneyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Eastmoney Miaoxiang", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for key, value := range req.Input {
		body[key] = value
	}
	for _, key := range []string{"query", "keyword", "toolQuery"} {
		if text, exists := body[key]; exists {
			value, err := providers.ProviderInputString(map[string]any{key: text}, key)
			if err != nil {
				return nil, err
			}
			body[key] = value
		}
	}
	if req.ActionID == "eastmoney_miaoxiang.screen_stocks" {
		if _, exists := body["pageNo"]; !exists {
			body["pageNo"] = 1
		}
		if _, exists := body["pageSize"]; !exists {
			body["pageSize"] = 20
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost, URL: e.baseURL() + route, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, "Eastmoney Miaoxiang returned invalid JSON"), secret)
	}
	statusCode, _ := envelope["status"].(float64)
	success, ok := envelope["success"].(bool)
	if status < 200 || status >= 300 || statusCode != 0 || (ok && !success) {
		message, _ := envelope["message"].(string)
		if message == "" {
			message = "Invalid or unsuccessful response"
		}
		code := "unknown"
		if value, exists := envelope["status"]; exists && value != nil {
			code = fmt.Sprint(value)
		}
		detail := fmt.Sprintf("Eastmoney Miaoxiang request failed (HTTP %d, status %s): %s", status, code, message)
		providerStatus := status
		if providerStatus >= 200 && providerStatus < 300 {
			providerStatus = http.StatusBadGateway
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(providerStatus, detail), secret)
	}
	if req.ActionID == "eastmoney_miaoxiang.screen_stocks" {
		if data, ok := envelope["data"].(map[string]any); ok {
			if data["code"] != nil && fmt.Sprint(data["code"]) != "100" {
				message, _ := data["msg"].(string)
				if message == "" {
					message = "Screening query could not be parsed"
				}
				detail := fmt.Sprintf("Eastmoney Miaoxiang screening failed (%s): %s", fmt.Sprint(data["code"]), message)

				return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, detail), secret)
			}
		}
	}

	return envelope, nil
}
