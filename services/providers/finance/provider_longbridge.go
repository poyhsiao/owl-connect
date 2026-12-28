package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const longbridgeAPIBaseURL = "https://openapi.longbridge.com"

type LongbridgeRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var longbridgeRequiredFields = map[string][]string{
	"longbridge.ah_premium":                       []string{"symbol", "period", "count"},
	"longbridge.ah_premium_intraday":              []string{"symbol"},
	"longbridge.anomaly":                          []string{"market"},
	"longbridge.broker_holding":                   []string{"symbol", "period"},
	"longbridge.broker_holding_daily":             []string{"symbol", "brokerId"},
	"longbridge.broker_holding_detail":            []string{"symbol"},
	"longbridge.business_segments":                []string{"symbol"},
	"longbridge.business_segments_history":        []string{"symbol"},
	"longbridge.buyback":                          []string{"symbol"},
	"longbridge.company":                          []string{"symbol"},
	"longbridge.consensus":                        []string{"symbol"},
	"longbridge.constituent":                      []string{"symbol"},
	"longbridge.corp_action":                      []string{"symbol"},
	"longbridge.dividend":                         []string{"symbol"},
	"longbridge.dividend_detail":                  []string{"symbol"},
	"longbridge.estimate_max_buy_quantity":        []string{"symbol", "orderType", "side"},
	"longbridge.exchange_rate":                    nil,
	"longbridge.executive":                        []string{"symbol"},
	"longbridge.finance_calendar":                 []string{"startDate", "categories"},
	"longbridge.financial_report":                 []string{"symbol"},
	"longbridge.financial_report_latest":          []string{"symbol"},
	"longbridge.financial_report_snapshot":        []string{"symbol"},
	"longbridge.financial_statement":              []string{"symbol"},
	"longbridge.forecast_eps":                     []string{"symbol"},
	"longbridge.fund_holder":                      []string{"symbol"},
	"longbridge.get_market_temperature":           nil,
	"longbridge.get_order_detail":                 nil,
	"longbridge.industry_peers":                   []string{"symbol", "market"},
	"longbridge.industry_valuation":               []string{"symbol"},
	"longbridge.industry_valuation_dist":          []string{"symbol"},
	"longbridge.institution_rating":               []string{"symbol"},
	"longbridge.institution_rating_detail":        []string{"symbol"},
	"longbridge.institution_rating_history":       []string{"symbol"},
	"longbridge.institution_rating_industry_rank": []string{"symbol"},
	"longbridge.institutional_views":              []string{"symbol"},
	"longbridge.invest_relation":                  []string{"symbol"},
	"longbridge.list_account_cash":                nil,
	"longbridge.list_cash_flow":                   nil,
	"longbridge.list_filings":                     nil,
	"longbridge.list_fund_positions":              nil,
	"longbridge.list_history_executions":          nil,
	"longbridge.list_history_orders":              nil,
	"longbridge.list_market_temperature":          nil,
	"longbridge.list_news":                        nil,
	"longbridge.list_securities":                  nil,
	"longbridge.list_stock_positions":             nil,
	"longbridge.list_today_executions":            nil,
	"longbridge.list_today_orders":                nil,
	"longbridge.list_watchlist_groups":            nil,
	"longbridge.market_status":                    nil,
	"longbridge.market_stock_events":              nil,
	"longbridge.news":                             []string{"symbol"},
	"longbridge.operating":                        []string{"symbol"},
	"longbridge.option_volume":                    []string{"symbol"},
	"longbridge.option_volume_daily":              []string{"symbol"},
	"longbridge.profit_analysis":                  nil,
	"longbridge.profit_analysis_by_market":        nil,
	"longbridge.profit_analysis_detail":           []string{"symbol"},
	"longbridge.profit_analysis_flows":            []string{"symbol"},
	"longbridge.profit_analysis_sublist":          nil,
	"longbridge.rank_categories":                  nil,
	"longbridge.rank_list":                        []string{"key"},
	"longbridge.screener_indicators":              nil,
	"longbridge.screener_recommend_strategies":    []string{"market"},
	"longbridge.screener_search":                  nil,
	"longbridge.screener_strategy":                []string{"id"},
	"longbridge.screener_user_strategies":         []string{"market"},
	"longbridge.shareholder":                      []string{"symbol"},
	"longbridge.shareholder_detail":               []string{"symbol", "objectId"},
	"longbridge.shareholder_top":                  []string{"symbol"},
	"longbridge.short_margin":                     nil,
	"longbridge.short_positions":                  []string{"symbol"},
	"longbridge.short_trades":                     []string{"symbol"},
	"longbridge.stock_rating_history":             []string{"symbol"},
	"longbridge.stock_ratings":                    []string{"symbol"},
	"longbridge.trade_stats":                      []string{"symbol"},
	"longbridge.valuation":                        []string{"symbol"},
	"longbridge.valuation_comparison":             []string{"symbol", "currency"},
	"longbridge.valuation_history":                []string{"symbol"},
	"longbridge.valuation_rank":                   []string{"symbol"},
}

var longbridgeRoutes = map[string]LongbridgeRoute{
	"longbridge.ah_premium": {
		Method: "GET",
		Path:   "/v1/quote/ahpremium/klines",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"line_num":   "count",
			"line_type":  "period",
		},
		ExtraRequired: []string{"symbol", "period", "count"},
	},
	"longbridge.ah_premium_intraday": {
		Method: "GET",
		Path:   "/v1/quote/ahpremium/timeshares",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		FixedQuery: map[string]string{
			"days": "1",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.anomaly": {
		Method: "GET",
		Path:   "/v1/quote/changes",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"market":     "market",
			"size":       "size",
		},
		FixedQuery: map[string]string{
			"category": "0",
			"size":     "50",
		},
		ExtraRequired: []string{"market"},
	},
	"longbridge.broker_holding": {
		Method: "GET",
		Path:   "/v1/quote/broker-holding",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"type":       "period",
		},
		ExtraRequired: []string{"symbol", "period"},
	},
	"longbridge.broker_holding_daily": {
		Method: "GET",
		Path:   "/v1/quote/broker-holding/daily",
		QueryMap: map[string]string{
			"counter_id":   "symbol",
			"parti_number": "brokerId",
		},
		ExtraRequired: []string{"symbol", "brokerId"},
	},
	"longbridge.broker_holding_detail": {
		Method: "GET",
		Path:   "/v1/quote/broker-holding/detail",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.business_segments": {
		Method: "GET",
		Path:   "/v1/quote/fundamentals/business-segments",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.business_segments_history": {
		Method: "GET",
		Path:   "/v1/quote/fundamentals/business-segments/history",
		QueryMap: map[string]string{
			"cate":       "category",
			"counter_id": "symbol",
			"report":     "report",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.buyback": {
		Method: "GET",
		Path:   "/v1/quote/buy-backs",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.company": {
		Method: "GET",
		Path:   "/v1/quote/comp-overview",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.consensus": {
		Method: "GET",
		Path:   "/v1/quote/financial-consensus-detail",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.constituent": {
		Method: "GET",
		Path:   "/v1/quote/index-constituents",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.corp_action": {
		Method: "GET",
		Path:   "/v1/quote/company-act",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		FixedQuery: map[string]string{
			"req_type": "1",
			"version":  "3",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.dividend": {
		Method: "GET",
		Path:   "/v1/quote/dividends",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"page":       "page",
			"size":       "size",
			"year":       "year",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.dividend_detail": {
		Method: "GET",
		Path:   "/v1/quote/dividends/details",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.estimate_max_buy_quantity": {
		Method: "GET",
		Path:   "/v1/trade/estimate/buy_limit",
		QueryMap: map[string]string{
			"currency":          "currency",
			"fractional_shares": "fractionalShares",
			"market":            "market",
			"order_id":          "orderId",
			"order_type":        "orderType",
			"price":             "price",
			"side":              "side",
			"symbol":            "symbol",
		},
		ExtraRequired: []string{"symbol", "orderType", "side"},
	},
	"longbridge.exchange_rate": {
		Method: "GET",
		Path:   "/v1/asset/exchange_rates",
	},
	"longbridge.executive": {
		Method: "GET",
		Path:   "/v1/quote/company-professionals",
		QueryMap: map[string]string{
			"counter_ids": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.finance_calendar": {
		Method: "GET",
		Path:   "/v1/quote/finance_calendar",
		QueryMap: map[string]string{
			"count":         "count",
			"counter_ids[]": "symbols",
			"date":          "startDate",
			"date_end":      "endDate",
			"markets[]":     "market",
			"star[]":        "star",
			"types[]":       "categories",
		},
		FixedQuery: map[string]string{
			"next":   "later",
			"offset": "0",
		},
		ExtraRequired: []string{"startDate", "categories"},
	},
	"longbridge.financial_report": {
		Method: "GET",
		Path:   "/v1/quote/financial-reports",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"kind":       "kind",
			"report":     "period",
		},
		FixedQuery: map[string]string{
			"kind": "ALL",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.financial_report_latest": {
		Method: "GET",
		Path:   "/v1/quote/financials/latest-report",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.financial_report_snapshot": {
		Method: "GET",
		Path:   "/v1/quote/financials/earnings-snapshot",
		QueryMap: map[string]string{
			"counter_id":    "symbol",
			"fiscal_period": "fiscalPeriod",
			"fiscal_year":   "fiscalYear",
			"report":        "report",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.financial_statement": {
		Method: "GET",
		Path:   "/v1/quote/financials/statements",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"kind":       "kind",
			"report":     "period",
		},
		FixedQuery: map[string]string{
			"kind":   "IS",
			"report": "af",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.forecast_eps": {
		Method: "GET",
		Path:   "/v1/quote/forecast-eps",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.fund_holder": {
		Method: "GET",
		Path:   "/v1/quote/fund-holders",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"limit":      "limit",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.get_market_temperature": {
		Method: "GET",
		Path:   "/v1/quote/market_temperature",
		QueryMap: map[string]string{
			"market": "market",
		},
		ExtraRequired: []string{"market"},
	},
	"longbridge.get_order_detail": {
		Method: "GET",
		Path:   "/v1/trade/order",
		QueryMap: map[string]string{
			"order_id": "orderId",
		},
		ExtraRequired: []string{"orderId"},
	},
	"longbridge.industry_peers": {
		Method: "GET",
		Path:   "/v1/quote/industries/peers",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"market":     "market",
		},
		FixedQuery: map[string]string{
			"industry_id": "",
			"type":        "1",
		},
		ExtraRequired: []string{"symbol", "market"},
	},
	"longbridge.industry_valuation": {
		Method: "GET",
		Path:   "/v1/quote/industry-valuation-comparison",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"currency":   "currency",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.industry_valuation_dist": {
		Method: "GET",
		Path:   "/v1/quote/industry-valuation-distribution",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.institution_rating": {
		Method: "GET",
		Path:   "/v1/quote/institution-rating-latest",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.institution_rating_detail": {
		Method: "GET",
		Path:   "/v1/quote/institution-ratings/detail",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.institution_rating_history": {
		Method: "GET",
		Path:   "/v1/quote/institution-ratings",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.institution_rating_industry_rank": {
		Method: "GET",
		Path:   "/v1/quote/institution-ratings/industry-rank",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"page":       "page",
			"size":       "size",
		},
		FixedQuery: map[string]string{
			"page": "1",
			"size": "20",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.institutional_views": {
		Method: "GET",
		Path:   "/v1/quote/ratings/institutional",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.invest_relation": {
		Method: "GET",
		Path:   "/v1/quote/invest-relations",
		QueryMap: map[string]string{
			"count":      "count",
			"counter_id": "symbol",
		},
		FixedQuery: map[string]string{
			"count": "0",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.list_account_cash": {
		Method: "GET",
		Path:   "/v1/asset/account",
		QueryMap: map[string]string{
			"currency": "currency",
		},
	},
	"longbridge.list_cash_flow": {
		Method: "GET",
		Path:   "/v1/asset/cashflow",
		QueryMap: map[string]string{
			"business_type": "businessType",
			"end_time":      "endTime",
			"page":          "page",
			"size":          "size",
			"start_time":    "startTime",
			"symbol":        "symbols",
		},
	},
	"longbridge.list_filings": {
		Method: "GET",
		Path:   "/v1/quote/filings",
		QueryMap: map[string]string{
			"symbol": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.list_fund_positions": {
		Method: "GET",
		Path:   "/v1/asset/fund",
		QueryMap: map[string]string{
			"symbol": "symbols",
		},
	},
	"longbridge.list_history_executions": {
		Method: "GET",
		Path:   "/v1/trade/execution/history",
		QueryMap: map[string]string{
			"end_at":   "endAt",
			"order_id": "orderId",
			"page":     "page",
			"start_at": "startAt",
			"symbol":   "symbol",
		},
	},
	"longbridge.list_history_orders": {
		Method: "GET",
		Path:   "/v1/trade/order/history",
		QueryMap: map[string]string{
			"end_at":   "endAt",
			"market":   "market",
			"page":     "page",
			"side":     "side",
			"size":     "size",
			"start_at": "startAt",
			"status":   "statuses",
			"symbol":   "symbol",
		},
	},
	"longbridge.list_market_temperature": {
		Method: "GET",
		Path:   "/v1/quote/history_market_temperature",
		QueryMap: map[string]string{
			"end_date":   "endDate",
			"market":     "market",
			"start_date": "startDate",
		},
		ExtraRequired: []string{"market", "startDate", "endDate"},
	},
	"longbridge.list_news": {
		Method:        "GET",
		Path:          "/v1/content/{symbol}/news",
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.list_securities": {
		Method: "GET",
		Path:   "/v1/quote/get_security_list",
		QueryMap: map[string]string{
			"category": "category",
			"market":   "market",
		},
		ExtraRequired: []string{"market", "category"},
	},
	"longbridge.list_stock_positions": {
		Method: "GET",
		Path:   "/v1/asset/stock",
		QueryMap: map[string]string{
			"symbol": "symbols",
		},
	},
	"longbridge.list_today_executions": {
		Method: "GET",
		Path:   "/v1/trade/execution/today",
		QueryMap: map[string]string{
			"order_id": "orderId",
			"symbol":   "symbol",
		},
	},
	"longbridge.list_today_orders": {
		Method: "GET",
		Path:   "/v1/trade/order/today",
		QueryMap: map[string]string{
			"market":   "market",
			"order_id": "orderId",
			"page":     "page",
			"side":     "side",
			"size":     "size",
			"status":   "statuses",
			"symbol":   "symbol",
		},
	},
	"longbridge.list_watchlist_groups": {
		Method: "GET",
		Path:   "/v1/watchlist/groups",
	},
	"longbridge.market_status": {
		Method: "GET",
		Path:   "/v1/quote/market-status",
	},
	"longbridge.market_stock_events": {
		Method: "POST",
		Path:   "/v1/quote/market/stock-events",
	},
	"longbridge.news": {
		Method:        "GET",
		Path:          "/v1/content/{symbol}/news",
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.operating": {
		Method: "GET",
		Path:   "/v1/quote/operatings",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"report":     "report",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.option_volume": {
		Method: "GET",
		Path:   "/v1/quote/option-volume-stats",
		QueryMap: map[string]string{
			"underlying_counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.option_volume_daily": {
		Method: "GET",
		Path:   "/v1/quote/option-volume-stats/daily",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"line_num":   "count",
			"timestamp":  "timestamp",
		},
		FixedQuery: map[string]string{
			"direction": "1",
			"line_num":  "20",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.profit_analysis": {
		Method: "GET",
		Path:   "/v1/portfolio/profit-analysis-summary",
		QueryMap: map[string]string{
			"end":   "endDate",
			"start": "startDate",
		},
	},
	"longbridge.profit_analysis_by_market": {
		Method: "GET",
		Path:   "/v1/portfolio/profit-analysis/by-market",
		QueryMap: map[string]string{
			"currency": "currency",
			"end":      "endDate",
			"market":   "market",
			"page":     "page",
			"size":     "size",
			"start":    "startDate",
		},
		FixedQuery: map[string]string{
			"page": "1",
			"size": "50",
		},
	},
	"longbridge.profit_analysis_detail": {
		Method: "GET",
		Path:   "/v1/portfolio/profit-analysis/detail",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"end":        "endDate",
			"start":      "startDate",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.profit_analysis_flows": {
		Method: "GET",
		Path:   "/v1/portfolio/profit-analysis/flows",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"derivative": "derivative",
			"end":        "endDate",
			"page":       "page",
			"size":       "size",
			"start":      "startDate",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.profit_analysis_sublist": {
		Method: "GET",
		Path:   "/v1/portfolio/profit-analysis-sublist",
		QueryMap: map[string]string{
			"end":            "endDate",
			"profit_or_loss": "profitOrLoss",
			"start":          "startDate",
		},
		FixedQuery: map[string]string{
			"profit_or_loss": "all",
		},
	},
	"longbridge.rank_categories": {
		Method: "GET",
		Path:   "/v1/quote/market/rank/categories",
	},
	"longbridge.rank_list": {
		Method: "GET",
		Path:   "/v1/quote/market/rank/list",
		QueryMap: map[string]string{
			"key":          "key",
			"market":       "market",
			"need_article": "needArticle",
			"size":         "size",
		},
		FixedQuery: map[string]string{
			"delay_bmp":    "false",
			"need_article": "false",
			"size":         "20",
		},
		ExtraRequired: []string{"key"},
	},
	"longbridge.screener_indicators": {
		Method: "GET",
		Path:   "/v1/quote/ai/screener/indicators",
	},
	"longbridge.screener_recommend_strategies": {
		Method: "GET",
		Path:   "/v1/quote/ai/screener/strategies/recommend",
		QueryMap: map[string]string{
			"market": "market",
		},
		ExtraRequired: []string{"market"},
	},
	"longbridge.screener_search": {
		Method: "POST",
		Path:   "/v1/quote/ai/screener/search",
	},
	"longbridge.screener_strategy": {
		Method:        "GET",
		Path:          "/v1/quote/ai/screener/strategy/{id}",
		ExtraRequired: []string{"id"},
	},
	"longbridge.screener_user_strategies": {
		Method: "GET",
		Path:   "/v1/quote/ai/screener/strategies/mine",
		QueryMap: map[string]string{
			"market": "market",
		},
		ExtraRequired: []string{"market"},
	},
	"longbridge.shareholder": {
		Method: "GET",
		Path:   "/v1/quote/shareholders",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"range":      "range",
			"sort_field": "sortField",
			"sort_order": "sortOrder",
		},
		FixedQuery: map[string]string{
			"position": "detail",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.shareholder_detail": {
		Method: "GET",
		Path:   "/v1/quote/shareholders/holding",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"object_id":  "objectId",
		},
		ExtraRequired: []string{"symbol", "objectId"},
	},
	"longbridge.shareholder_top": {
		Method: "GET",
		Path:   "/v1/quote/shareholders/top",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.short_margin": {
		Method: "GET",
		Path:   "/v1/asset/cash/short-margin",
	},
	"longbridge.short_positions": {
		Method: "GET",
		Path:   "/v1/quote/short-positions/us",
		QueryMap: map[string]string{
			"counter_id":     "symbol",
			"last_timestamp": "lastTimestamp",
			"page_size":      "count",
		},
		FixedQuery: map[string]string{
			"page_size": "20",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.short_trades": {
		Method: "GET",
		Path:   "/v1/quote/short-trades/us",
		QueryMap: map[string]string{
			"counter_id":     "symbol",
			"last_timestamp": "lastTimestamp",
			"page_size":      "count",
		},
		FixedQuery: map[string]string{
			"page_size": "20",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.stock_rating_history": {
		Method: "GET",
		Path:   "/v1/quote/ratings/history",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.stock_ratings": {
		Method: "GET",
		Path:   "/v1/quote/ratings",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.trade_stats": {
		Method: "GET",
		Path:   "/v1/quote/trades-statistics",
		QueryMap: map[string]string{
			"counter_id": "symbol",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.valuation": {
		Method: "GET",
		Path:   "/v1/quote/valuation",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"indicator":  "indicator",
			"range":      "range",
		},
		FixedQuery: map[string]string{
			"indicator": "pe",
			"range":     "1",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.valuation_comparison": {
		Method: "GET",
		Path:   "/v1/quote/compare/valuation",
		QueryMap: map[string]string{
			"comparison_counter_ids": "comparisonSymbols",
			"counter_id":             "symbol",
			"currency":               "currency",
		},
		ExtraRequired: []string{"symbol", "currency"},
	},
	"longbridge.valuation_history": {
		Method: "GET",
		Path:   "/v1/quote/valuation/detail",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"indicator":  "indicator",
		},
		ExtraRequired: []string{"symbol"},
	},
	"longbridge.valuation_rank": {
		Method: "GET",
		Path:   "/v1/quote/valuation/rank",
		QueryMap: map[string]string{
			"counter_id": "symbol",
			"end_date":   "endDate",
			"start_date": "startDate",
		},
		ExtraRequired: []string{"symbol"},
	},
}

type LongbridgeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLongbridgeExecutor() *LongbridgeExecutor {
	return &LongbridgeExecutor{client: http.DefaultClient, baseURL: longbridgeAPIBaseURL}
}

func (e *LongbridgeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := longbridgeRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Longbridge")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range longbridgeRequiredFields[req.ActionID] {
		if err := longbridgeRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := longbridgeRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if rule, ok := longbridgePathRules[req.ActionID]; ok {
		value := strings.TrimSpace(providers.ProviderStringValue(input[rule.InputName]))
		if value == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", rule.InputName)
		}
		switch rule.Kind {
		case "pathParam":
			path = strings.ReplaceAll(path, rule.Token, url.QueryEscape(value))
		case "symbolMarketPath":
			if resolved, ok := rule.Paths[strings.ToUpper(value)]; ok {
				path = resolved
			} else if strings.HasSuffix(strings.ToUpper(value), ".HK") {
				path = rule.Paths["HK"]
			} else {
				path = rule.Paths["US"]
			}
		}
	}

	for _, key := range route.PathKeys {
		value, err := longbridgePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := longbridgePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}
	if err := longbridgeApplyQuery(req.ActionID, input, query); err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := longbridgeCustomBody(req.ActionID, input, headers)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(longbridgeStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Longbridge"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Longbridge"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func longbridgeBuildBody(input map[string]any, route LongbridgeRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func longbridgeRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func longbridgePathValue(input map[string]any, name string) (string, error) {
	if err := longbridgeRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func longbridgeStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

type longbridgePathRule struct {
	Kind, InputName, Token string
	Paths                  map[string]string
}

var longbridgePathRules = map[string]longbridgePathRule{
	"longbridge.short_positions":   {Kind: "symbolMarketPath", InputName: "symbol", Paths: map[string]string{"HK": "/v1/quote/short-positions/hk", "US": "/v1/quote/short-positions/us"}},
	"longbridge.short_trades":      {Kind: "symbolMarketPath", InputName: "symbol", Paths: map[string]string{"HK": "/v1/quote/short-trades/hk", "US": "/v1/quote/short-trades/us"}},
	"longbridge.news":              {Kind: "pathParam", InputName: "symbol", Token: "{symbol}"},
	"longbridge.screener_strategy": {Kind: "pathParam", InputName: "id", Token: "{id}"},
}

var longbridgeQueryTransforms = map[string]map[string]string{
	"longbridge.broker_holding":                   map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.broker_holding_detail":            map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.broker_holding_daily":             map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.ah_premium":                       map[string]string{"counter_id": "symbolToCounterId", "line_type": "ahPremiumPeriod"},
	"longbridge.ah_premium_intraday":              map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.trade_stats":                      map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.anomaly":                          map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.constituent":                      map[string]string{"counter_id": "indexSymbolToCounterId"},
	"longbridge.finance_calendar":                 map[string]string{"counter_ids[]": "symbolsToCounterIds"},
	"longbridge.rank_list":                        map[string]string{"key": "rankKey", "need_article": "booleanString"},
	"longbridge.option_volume":                    map[string]string{"underlying_counter_id": "symbolToCounterId"},
	"longbridge.option_volume_daily":              map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.financial_report":                 map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.financial_report_latest":          map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.financial_report_snapshot":        map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.financial_statement":              map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.dividend":                         map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.dividend_detail":                  map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.forecast_eps":                     map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.consensus":                        map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.valuation":                        map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.valuation_history":                map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.valuation_rank":                   map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.valuation_comparison":             map[string]string{"counter_id": "symbolToCounterId", "comparison_counter_ids": "symbolsToCounterIdsJson"},
	"longbridge.industry_valuation":               map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.industry_valuation_dist":          map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.industry_peers":                   map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.company":                          map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.executive":                        map[string]string{"counter_ids": "symbolToCounterId"},
	"longbridge.shareholder":                      map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.shareholder_top":                  map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.shareholder_detail":               map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.fund_holder":                      map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.corp_action":                      map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.invest_relation":                  map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.operating":                        map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.business_segments":                map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.business_segments_history":        map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.buyback":                          map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.institution_rating":               map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.institution_rating_detail":        map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.institution_rating_history":       map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.institution_rating_industry_rank": map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.institutional_views":              map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.stock_ratings":                    map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.stock_rating_history":             map[string]string{"counter_id": "symbolToCounterId"},
	"longbridge.profit_analysis":                  map[string]string{"start": "dateToUnixStart", "end": "dateToUnixEnd"},
	"longbridge.profit_analysis_detail":           map[string]string{"counter_id": "symbolToCounterId", "start": "dateToUnixStart", "end": "dateToUnixEnd"},
	"longbridge.profit_analysis_by_market":        map[string]string{"start": "dateToUnixStart", "end": "dateToUnixEnd"},
	"longbridge.profit_analysis_flows":            map[string]string{"counter_id": "symbolToCounterId", "derivative": "booleanString", "start": "dateToUnixStart", "end": "dateToUnixEnd"},
	"longbridge.profit_analysis_sublist":          map[string]string{"start": "dateToUnixStart", "end": "dateToUnixEnd"},
}

var longbridgeRepeatArrays = map[string]map[string]string{
	"longbridge.finance_calendar":     map[string]string{"types[]": "categories", "counter_ids[]": "symbols", "star[]": "star"},
	"longbridge.valuation_comparison": map[string]string{"comparison_counter_ids": "comparisonSymbols"},
}

var longbridgeDynamicDefaults = map[string][]map[string]string{
	"longbridge.rank_list":           []map[string]string{{"apiName": "market", "kind": "rankMarket", "inputName": "key"}},
	"longbridge.short_positions":     []map[string]string{{"apiName": "last_timestamp", "kind": "unixNowSeconds"}},
	"longbridge.short_trades":        []map[string]string{{"apiName": "last_timestamp", "kind": "unixNowSeconds"}},
	"longbridge.option_volume_daily": []map[string]string{{"apiName": "timestamp", "kind": "unixNowSeconds"}},
}

func longbridgeSymbolToCounterID(value string) string {
	value = strings.TrimSpace(value)
	idx := strings.LastIndex(value, ".")
	if idx < 0 {
		return value
	}
	code, market := value[:idx], strings.ToUpper(value[idx+1:])
	if market == "HK" && code != "" {
		allDigits := true
		for _, r := range code {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			code = strings.TrimLeft(code, "0")
			if code == "" {
				code = "0"
			}
		}
	}
	prefix := "ST/"
	if strings.HasPrefix(code, ".") {
		prefix = "IX/"
	}
	return prefix + market + "/" + code
}

func longbridgeApplyTransform(transform, value string) (string, error) {
	value = strings.TrimSpace(value)
	switch transform {
	case "symbolToCounterId":
		return longbridgeSymbolToCounterID(value), nil
	case "indexSymbolToCounterId":
		if !strings.HasPrefix(value, ".") {
			idx := strings.LastIndex(value, ".")
			return "IX/" + strings.ToUpper(value[idx+1:]) + "/" + value[:idx], nil
		}
		return longbridgeSymbolToCounterID(value), nil
	case "rankKey":
		if !strings.HasPrefix(value, "ib_") {
			return "ib_" + value, nil
		}
		return value, nil
	case "booleanString":
		if value == "true" || value == "1" {
			return "true", nil
		}
		return "false", nil
	case "dateToUnixStart", "dateToUnixEnd":
		parsed, err := time.Parse("2006-01-02", value)
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a valid YYYY-MM-DD date.", value)
		}
		timestamp := parsed.Unix()
		if transform == "dateToUnixEnd" {
			timestamp += 86399
		}
		return strconv.FormatInt(timestamp, 10), nil
	case "ahPremiumPeriod":
		switch strings.ToLower(value) {
		case "1m", "min1", "1":
			return "1", nil
		case "5m", "min5", "5":
			return "5", nil
		case "15m", "min15", "15":
			return "15", nil
		case "30m", "min30", "30":
			return "30", nil
		case "60m", "min60", "60":
			return "60", nil
		case "week", "w", "2000":
			return "2000", nil
		case "month", "m", "3000":
			return "3000", nil
		case "year", "y", "4000":
			return "4000", nil
		default:
			return "1000", nil
		}
	default:
		return value, nil
	}
}

func longbridgeApplyQuery(action string, input map[string]any, query url.Values) error {
	for key, transform := range longbridgeQueryTransforms[action] {
		if value := query.Get(key); value != "" {
			resolved, err := longbridgeApplyTransform(transform, value)
			if err != nil {
				return err
			}
			query.Set(key, resolved)
		}
	}
	for key, inputName := range longbridgeRepeatArrays[action] {
		items, ok := input[inputName].([]any)
		if !ok {
			continue
		}
		transform := longbridgeQueryTransforms[action][key]
		query.Del(key)
		values := make([]string, 0, len(items))
		for _, item := range items {
			value := providers.ProviderStringValue(item)
			if transform == "symbolsToCounterIds" || transform == "symbolsToCounterIdsJson" {
				value = longbridgeSymbolToCounterID(value)
			}
			values = append(values, value)
		}
		if transform == "symbolsToCounterIdsJson" {
			encoded, err := json.Marshal(values)
			if err != nil {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", inputName)
			}
			query.Set(key, string(encoded))
		} else {
			for _, value := range values {
				query.Add(key, value)
			}
		}
	}
	for _, def := range longbridgeDynamicDefaults[action] {
		if query.Get(def["apiName"]) == "" {
			query.Set(def["apiName"], strconv.FormatInt(time.Now().Unix(), 10))
		}
	}
	for _, def := range longbridgeDynamicDefaults[action] {
		if def["kind"] == "rankMarket" {
			key := strings.TrimSpace(providers.ProviderStringValue(input[def["inputName"]]))
			if !strings.HasPrefix(key, "ib_") {
				key = "ib_" + key
			}
			suffix := "US"
			if idx := strings.LastIndex(key, "-"); idx >= 0 {
				candidate := strings.ToUpper(key[idx+1:])
				switch candidate {
				case "HK", "US", "CN", "SG":
					suffix = candidate
				}
			}
			query.Set(def["apiName"], suffix)
		}
	}
	return nil
}

func longbridgeCustomBody(action string, input map[string]any, headers map[string]string) (any, error) {
	switch action {
	case "longbridge.market_stock_events":
		payload := map[string]any{"next_params": map[string]any{}, "date": "", "limit": 20, "sort": 2, "markets": []any{}}
		for key, field := range map[string]string{"markets": "markets", "limit": "limit", "sort": "sort", "date": "date"} {
			if value := input[field]; value != nil {
				payload[key] = value
			}
		}
		return payload, nil
	case "longbridge.screener_search":
		payload := providers.ProviderCompactMap(map[string]any{
			"market": input["market"], "filters": input["filters"], "conditions": input["conditions"],
			"returns": input["returns"], "extra_returns": input["extraReturns"],
			"page": input["page"], "size": input["size"],
			"sort_by_key": input["sortByKey"], "sort_by": input["sortBy"], "sort_order": input["sortOrder"],
		})
		if payload["market"] == nil {
			payload["market"] = "US"
		}
		if payload["filters"] == nil {
			payload["filters"] = []any{}
		}
		if payload["returns"] == nil {
			payload["returns"] = []any{"filter_prevclose", "filter_prevchg", "filter_marketcap", "filter_salesgrowthyoy", "filter_pettm", "filter_pbmrq", "filter_industry"}
		}
		if payload["sort_by"] == nil {
			payload["sort_by"] = 0
		}
		if payload["sort_order"] == nil {
			payload["sort_order"] = 1
		}
		if payload["page"] == nil {
			payload["page"] = 0
		}
		if payload["size"] == nil {
			payload["size"] = 20
		}
		payload["industries"] = []any{}
		return payload, nil
	default:
		return nil, nil
	}
}
