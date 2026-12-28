package finance

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const wisburgDefaultBaseURL = "https://api-omen.wisburg.com"

type wisburgExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWisburgExecutor() *wisburgExecutor {
	return &wisburgExecutor{client: http.DefaultClient, baseURL: wisburgDefaultBaseURL}
}

var wisburgDetailKeys = map[string]string{
	"wisburg.get_report":         "report",
	"wisburg.get_archive":        "report",
	"wisburg.get_company_report": "report",
	"wisburg.get_earnings_call":  "report",
	"wisburg.get_am_report":      "report",
	"wisburg.get_article":        "article",
	"wisburg.get_mikko_log":      "log",
}

func (e *wisburgExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Wisburg",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Validate: func(action string, input map[string]any) error {
			if _, ok := wisburgDetailKeys[action]; !ok {
				return nil
			}
			id, present := input["id"]
			if present && id != nil {
				number, ok := providers.ProviderInteger(id)
				if !ok || number < 1 {
					return contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
				}
			}
			return nil
		},
		Routes: map[string]providers.RESTRoute{
			"wisburg.list_reports":         {Method: http.MethodGet, Path: "/api/reports", Query: wisburgListQuery()},
			"wisburg.list_archives":        {Method: http.MethodGet, Path: "/api/archives", Query: wisburgListQuery()},
			"wisburg.list_company_reports": {Method: http.MethodGet, Path: "/api/company-reports", Query: wisburgListQuery()},
			"wisburg.list_earnings_calls":  {Method: http.MethodGet, Path: "/api/earningscalls", Query: wisburgListQuery()},
			"wisburg.list_articles":        {Method: http.MethodGet, Path: "/api/articles", Query: wisburgListQuery()},
			"wisburg.list_market_daily":    {Method: http.MethodGet, Path: "/api/market-daily", Query: wisburgListQuery()},
			"wisburg.list_feed":            {Method: http.MethodGet, Path: "/api/feed", Query: wisburgListQuery()},
			"wisburg.list_images":          {Method: http.MethodGet, Path: "/api/images", Query: wisburgListQuery()},
			"wisburg.list_am_reports":      {Method: http.MethodGet, Path: "/api/am-reports", Query: wisburgListQuery()},
			"wisburg.list_mikko_logs":      {Method: http.MethodGet, Path: "/api/mikko-logs", Query: wisburgListQuery()},
			"wisburg.get_report":           {Method: http.MethodGet, Path: "/api/reports/{id}", PathParams: map[string]string{"id": "id"}, Required: []string{"id"}},
			"wisburg.get_archive":          {Method: http.MethodGet, Path: "/api/archives/{id}", PathParams: map[string]string{"id": "id"}, Required: []string{"id"}},
			"wisburg.get_company_report":   {Method: http.MethodGet, Path: "/api/company-reports/{id}", PathParams: map[string]string{"id": "id"}, Required: []string{"id"}},
			"wisburg.get_earnings_call":    {Method: http.MethodGet, Path: "/api/earningscalls/{id}", PathParams: map[string]string{"id": "id"}, Required: []string{"id"}},
			"wisburg.get_article":          {Method: http.MethodGet, Path: "/api/articles/{id}", PathParams: map[string]string{"id": "id"}, Required: []string{"id"}},
			"wisburg.get_am_report":        {Method: http.MethodGet, Path: "/api/am-reports/{id}", PathParams: map[string]string{"id": "id"}, Required: []string{"id"}},
			"wisburg.get_mikko_log":        {Method: http.MethodGet, Path: "/api/mikko-logs/{id}", PathParams: map[string]string{"id": "id"}, Required: []string{"id"}},
		},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if !ok {
				return ""
			}
			if message := providers.ProviderOptionalString(record, "message"); message != "" {
				return message
			}
			if code, ok, _ := providers.ProviderOptionalNumber(record, "code"); ok {
				return "Wisburg request failed (" + strconv.Itoa(int(code)) + ")"
			}
			_ = status
			return ""
		},
		Transform: wisburgTransform,
	}, req)
}

func wisburgListQuery() []string {
	return []string{"first", "after", "query", "startTime", "endTime"}
}

func wisburgTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wisburg returned an invalid payload.")
	}
	if code, ok, _ := providers.ProviderOptionalNumber(record, "code"); ok {
		if code != 200 {
			return nil, wisburgEnvelopeError(int(code), providers.ProviderOptionalString(record, "message"))
		}
	}
	if status, ok, _ := providers.ProviderOptionalNumber(record, "status"); ok && status == 1 {
		return nil, wisburgEnvelopeError(1002, providers.ProviderOptionalString(record, "message"))
	}
	requestID := providers.ProviderOptionalString(record, "request_id")
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wisburg returned an invalid data payload.")
	}
	if key, ok := wisburgDetailKeys[action]; ok {
		return map[string]any{"requestId": requestID, key: data}, nil
	}
	pageInfo, ok := data["page_info"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Wisburg returned an invalid page_info payload.")
	}
	items, ok := data["items"].([]any)
	if !ok {
		items = []any{}
	}
	cursor := providers.ProviderOptionalString(pageInfo, "end_cursor")
	if cursor != "" {
		if _, ok := pageInfo["end_cursor"].(string); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wisburg returned an invalid end_cursor payload.")
		}
	}
	return map[string]any{
		"requestId": requestID,
		"items":     items,
		"pageInfo":  map[string]any{"endCursor": cursor},
	}, nil
}

func wisburgEnvelopeError(code int, message string) error {
	if message == "" {
		message = "Wisburg request failed (" + strconv.Itoa(code) + ")"
	}
	if code >= 400 && code < 500 || code == 1001 || code == 1004 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
