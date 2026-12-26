package finance

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ftshareDefaultBaseURL = "https://market.ft.tech/gateway"

type ftshareExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFtshareExecutor() *ftshareExecutor {
	return &ftshareExecutor{client: http.DefaultClient, baseURL: ftshareDefaultBaseURL}
}

func (e *ftshareExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "FTShare",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("FTSHARE_API_KEY", ""),
		Headers: map[string]string{"content-type": "application/json"},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			copied := make(map[string]any, len(input)+3)
			for key, value := range input {
				copied[key] = value
			}
			if copied["report_type"] == "h1" {
				copied["report_type"] = "q2"
			}
			if action == "ftshare.list_companies" || copied["stock_code"] == nil {
				if copied["page"] == nil {
					copied["page"] = 1
				}
				if copied["page_size"] == nil {
					copied["page_size"] = 50
				}
			}
			return copied, nil
		},
		Routes: map[string]providers.RESTRoute{
			"ftshare.list_companies":          {Path: "/api/v1/market/data/company-list", ForwardQuery: true},
			"ftshare.get_income_statements":   {Path: "/api/v1/market/data/finance/income", ForwardQuery: true},
			"ftshare.get_balance_sheets":      {Path: "/api/v1/market/data/finance/balance", ForwardQuery: true},
			"ftshare.get_cashflow_statements": {Path: "/api/v1/market/data/finance/cashflow", ForwardQuery: true},
			"ftshare.get_earnings_reports":    {Path: "/api/v1/market/data/finance/stock-performance-express", ForwardQuery: true},
			"ftshare.get_earnings_forecasts":  {Path: "/api/v1/market/data/finance/stock-performance-forecast", ForwardQuery: true},
		},
		Message: ftshareErrorMessage,
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "FTShare response must be an object.")
			}
			if code, ok := record["code"].(float64); ok && code != 200 {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, ftshareErrorMessage(record, http.StatusOK))
			}
			return record, nil
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func ftshareErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, 4)
	if code := providers.ProviderStringValue(record["code"]); code != "" {
		parts = append(parts, code)
	}
	for _, key := range []string{"msg", "message"} {
		if value := providers.ProviderStringValue(record[key]); value != "" {
			parts = append(parts, value)
		}
	}
	if data, ok := record["data"].(map[string]any); ok {
		if reason := providers.ProviderStringValue(data["reason"]); reason != "" {
			parts = append(parts, reason)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "FTShare request failed: " + strings.Join(parts, ": ")
}
