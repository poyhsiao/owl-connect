package finance

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const quantDataAPIBaseURL = "https://api.quantdata.us"

type quantDataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQuantDataExecutor() *quantDataExecutor {
	return &quantDataExecutor{client: http.DefaultClient, baseURL: quantDataAPIBaseURL}
}

var quantDataEndpoints = map[string]string{
	"quant_data.get_gainers_losers":          "/v1/options/tool/gainers-losers",
	"quant_data.get_order_flow_consolidated": "/v1/options/tool/order-flow/consolidated",
	"quant_data.get_exposure_by_strike":      "/v1/options/tool/exposure-by-strike",
	"quant_data.get_exposure_by_expiration":  "/v1/options/tool/exposure-by-expiration",
	"quant_data.get_net_drift":               "/v1/options/tool/net-drift",
	"quant_data.get_net_flow":                "/v1/options/tool/net-flow",
	"quant_data.get_iv_rank":                 "/v1/options/tool/iv-rank",
	"quant_data.get_volatility_skew":         "/v1/options/tool/volatility-skew",
	"quant_data.get_dark_flow":               "/v1/equities/tool/dark-flow",
	"quant_data.get_dark_pool_levels":        "/v1/equities/tool/dark-pool-levels",
	"quant_data.get_equity_prints":           "/v1/equities/tool/equity-prints",
	"quant_data.get_news_articles":           "/v1/news/tool/news-articles",
}

func (e *quantDataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := quantDataEndpoints[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Quant Data", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if _, a := input["sessionDate"]; a {
		if _, b := input["timeRange"]; b {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sessionDate and timeRange are mutually exclusive.")
		}
		if _, b := input["snapshotTime"]; b {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sessionDate and snapshotTime are mutually exclusive.")
		}
	}
	if _, a := input["includes"]; a {
		if _, b := input["excludes"]; b {
			return nil, contract.Errorf(contract.ErrInvalidInput, "includes and excludes are mutually exclusive.")
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    input,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "content-type": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(quantDataStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Quant Data returned an invalid response object.")
	}
	return record, nil
}

func quantDataStatusError(status int, payload any) error {
	message := ""
	problemType := ""
	if record, ok := payload.(map[string]any); ok {
		problemType = providers.ProviderOptionalString(record, "type")
		if errors, ok := record["errors"].([]any); ok {
			parts := make([]string, 0, len(errors))
			for _, item := range errors {
				entry, ok := item.(map[string]any)
				if !ok {
					continue
				}
				text := providers.ProviderOptionalString(entry, "message")
				if field := providers.ProviderOptionalString(entry, "field"); field != "" {
					text = field + ": " + text
				}
				if text != "" {
					parts = append(parts, text)
				}
			}
			message = strings.Join(parts, "; ")
		}
		if message == "" {
			message = providers.ProviderOptionalString(record, "detail")
		}
		if agreement := providers.ProviderOptionalString(record, "agreementUrl"); agreement != "" && !strings.Contains(message, agreement) {
			message = strings.TrimSpace(message + " " + agreement)
		}
		if message == "" {
			message = providers.ProviderOptionalString(record, "title")
		}
	}
	if message == "" {
		message = fmt.Sprintf("Quant Data request failed with HTTP %d.", status)
	}
	if status == http.StatusTooManyRequests || problemType == "https://quantdata.us/errors/rate-limit-exceeded" {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if problemType == "https://quantdata.us/errors/authentication" || status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status >= 400 && status < 500 || problemType == "https://quantdata.us/errors/validation" || problemType == "https://quantdata.us/errors/bad-request" {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
