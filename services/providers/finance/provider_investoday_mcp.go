package finance

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const investodayMCPDefaultEndpoint = "https://data-api.investoday.net/data/mcp"

type investodayMCPExecutor struct {
	client   *http.Client
	endpoint string
}

func NewInvestodayMCPExecutor() *investodayMCPExecutor {
	return &investodayMCPExecutor{client: http.DefaultClient, endpoint: investodayMCPDefaultEndpoint}
}

func (e *investodayMCPExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Investoday MCP")
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "investoday_mcp.")
	toolName := ""
	arguments := map[string]any{}
	switch action {
	case "list_tools":
	case "call_tool":
		toolName, err = providers.ProviderInputString(req.Input, "toolName")
		if err != nil {
			return nil, err
		}
		if raw, exists := req.Input["arguments"]; exists && raw != nil {
			record, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "arguments must be a JSON object.")
			}
			arguments = record
		}
	default:
		mapped, ok := investodayMCPToolNames[action]
		if !ok {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
		toolName = mapped
		arguments = req.Input
		if arguments == nil {
			arguments = map[string]any{}
		}
		if action == "list_stock_adjusted_quotes" || action == "get_stock_val_indicators" {
			begin, _ := arguments["beginDate"].(string)
			end, _ := arguments["endDate"].(string)
			if (begin != "" && begin < "2020-01-01") || (begin != "" && end != "" && begin > end) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "beginDate must be on or after 2020-01-01 and no later than endDate.")
			}
		}
	}

	base := e.client
	if base == nil {
		base = http.DefaultClient
	}
	client := &http.Client{
		Transport: investodayMCPNoRedirect{base: base.Transport},
		Timeout:   base.Timeout,
		Jar:       base.Jar,
	}
	endpoint := strings.TrimRight(e.endpoint, "/") + "?apiKey=" + providers.JSEncode(apiKey)
	out, err := providers.MCPClient{
		Client:   client,
		Endpoint: endpoint,
		Headers:  map[string]string{"accept": "application/json, text/event-stream"},
		Label:    "Investoday MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		if action == "list_tools" {
			result, err := session.ListTools(ctx, nil)
			if err != nil {
				return nil, err
			}
			tools := make([]any, 0, len(result.Tools))
			for _, tool := range result.Tools {
				summary := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
				if tool.Description != "" {
					summary["description"] = tool.Description
				}
				if tool.Annotations != nil {
					summary["annotations"] = tool.Annotations
				}
				tools = append(tools, summary)
			}
			return map[string]any{"tools": tools}, nil
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			message := providers.MCPContentText(result)
			if strings.HasPrefix(message, "MCP error -32601:") || strings.HasPrefix(message, "MCP error -32602:") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Investoday MCP tool %s rejected the input: %s", toolName, message)
			}
			return nil, providers.MCPToolError("Investoday MCP", toolName, result)
		}
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}
		return map[string]any{"result": result}, nil
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	return out, nil
}

type investodayMCPNoRedirect struct{ base http.RoundTripper }

func (t investodayMCPNoRedirect) RoundTrip(request *http.Request) (*http.Response, error) {
	transport := t.base
	if transport == nil {
		transport = http.DefaultTransport
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest {
		_ = response.Body.Close()
		return nil, contract.Errorf(contract.ErrProviderRequest, "Investoday MCP returned an unexpected redirect.")
	}
	return response, nil
}

var investodayMCPToolNames = map[string]string{
	"entity_recognition":                       "entity_recognition",
	"generate_chart":                           "generate_chart",
	"generate_nex_chart":                       "generate_nex_chart",
	"get_announcement_content":                 "get_announcement_content",
	"get_chain_bond_issuers":                   "get_chain_bond_issuers",
	"get_chain_industry_info":                  "get_chain_industry_info",
	"get_chain_pro_relation":                   "get_chain_pro_relation",
	"get_chain_product_info":                   "get_chain_product_info",
	"get_chain_sec_basic_info":                 "get_chain_sec_basic_info",
	"get_cn_trade_calender_list":               "get_cn_trade_calender_list",
	"get_company_profiles":                     "get_company_profiles",
	"get_concept_realtime_quote":               "get_concept_realtime_quote",
	"get_concept_stock_realtime_quote":         "get_concept_stock_realtime_quote",
	"get_fin_health_history":                   "get_fin_health_history",
	"get_fund_award_records":                   "get_fund_award_records",
	"get_fund_basic_info":                      "get_fund_basic_info",
	"get_fund_categories":                      "get_fund_categories",
	"get_fund_code_assoc":                      "get_fund_code_assoc",
	"get_fund_company_evals":                   "get_fund_company_evals",
	"get_fund_listings_record":                 "get_fund_listings_record",
	"get_fund_manager_basic_info":              "get_fund_manager_basic_info",
	"get_fund_peer_avg_metric":                 "get_fund_peer_avg_metric",
	"get_fund_performance_attribution":         "get_fund_performance_attribution",
	"get_fund_quote_realtime":                  "get_fund_quote_realtime",
	"get_hk_stock_basic_info":                  "get_hk_stock_basic_info",
	"get_hk_stock_name_change":                 "get_hk_stock_name_change",
	"get_hk_stock_range_change":                "get_hk_stock_range_change",
	"get_hk_stock_transfers":                   "get_hk_stock_transfers",
	"get_hk_stock_turnrate":                    "get_hk_stock_turnrate",
	"get_hk_stock_valuations":                  "get_hk_stock_valuations",
	"get_index_basic_info":                     "get_index_basic_info",
	"get_index_range_gains":                    "get_index_range_gains",
	"get_index_realtime_quotes":                "get_index_realtime_quotes",
	"get_index_valuation":                      "get_index_valuation",
	"get_industry_financial_overview":          "get_industry_financial_overview",
	"get_industry_market_stats":                "get_industry_market_stats",
	"get_industry_realtime_quote":              "get_industry_realtime_quote",
	"get_industry_stock_realtime_quote":        "get_industry_stock_realtime_quote",
	"get_market_change_ratio_status":           "get_market_change_ratio_status",
	"get_report_earnings_forecast_rating":      "get_report_earnings_forecast_rating",
	"get_stk_fundamentals":                     "get_stk_fundamentals",
	"get_stk_investment_risks":                 "get_stk_investment_risks",
	"get_stk_sw_idu_returns":                   "get_stk_sw_idu_returns",
	"get_stk_unwind_sig_stat":                  "get_stk_unwind_sig_stat",
	"get_stock_basic_info":                     "get_stock_basic_info",
	"get_stock_business_themes":                "get_stock_business_themes",
	"get_stock_fin_subitem_score":              "get_stock_fin_subitem_score",
	"get_stock_finance_growth_ability":         "get_stock_finance_growth_ability",
	"get_stock_finance_growth_ability_hist":    "get_stock_finance_growth_ability_hist",
	"get_stock_finance_industry_compare":       "get_stock_finance_industry_compare",
	"get_stock_finance_profit_ability":         "get_stock_finance_profit_ability",
	"get_stock_finance_profit_ability_hist":    "get_stock_finance_profit_ability_hist",
	"get_stock_finance_strength":               "get_stock_finance_strength",
	"get_stock_finance_valuation":              "get_stock_finance_valuation",
	"get_stock_finance_valuation_hist":         "get_stock_finance_valuation_hist",
	"get_stock_financial_strength_ext_hist":    "get_stock_financial_strength_ext_hist",
	"get_stock_former_names":                   "get_stock_former_names",
	"get_stock_industries":                     "get_stock_industries",
	"get_stock_margin_requirement":             "get_stock_margin_requirement",
	"get_stock_margin_securities":              "get_stock_margin_securities",
	"get_stock_prospects":                      "get_stock_prospects",
	"get_stock_quote_realtime":                 "get_stock_quote_realtime",
	"get_stock_quote_rt_ext":                   "get_stock_quote_rt_ext",
	"get_stock_realtime_fund_flow":             "get_stock_realtime_fund_flow",
	"get_stock_realtime_quote_merge":           "get_stock_realtime_quote_merge",
	"get_stock_rights_issues":                  "get_stock_rights_issues",
	"get_stock_score":                          "get_stock_score",
	"get_stock_val_indicators":                 "get_stock_val_indicators",
	"get_trade_special_date":                   "get_trade_special_date",
	"is_trade_date":                            "is_trade_date",
	"list__idu_fin_ind_sol_avg":                "list__idu_fin_ind_sol_avg",
	"list_announcements":                       "list_announcements",
	"list_bonds_basic":                         "list_bonds_basic",
	"list_bonds_coupons":                       "list_bonds_coupons",
	"list_bonds_ratings":                       "list_bonds_ratings",
	"list_bonds_yield_curve":                   "list_bonds_yield_curve",
	"list_cb_basic":                            "list_cb_basic",
	"list_cb_daily":                            "list_cb_daily",
	"list_cb_plans":                            "list_cb_plans",
	"list_cb_valuation":                        "list_cb_valuation",
	"list_chain_com_main_pro":                  "list_chain_com_main_pro",
	"list_chain_pro_ind_maps":                  "list_chain_pro_ind_maps",
	"list_concept_etf_mapping":                 "list_concept_etf_mapping",
	"list_concept_hold_fund":                   "list_concept_hold_fund",
	"list_concept_hold_fund_batch":             "list_concept_hold_fund_batch",
	"list_concept_real_quote":                  "list_concept_real_quote",
	"list_concepts":                            "list_concepts",
	"list_currency_yield_history":              "list_currency_yield_history",
	"list_economic_cn_cpi":                     "list_economic_cn_cpi",
	"list_economic_cn_ppi":                     "list_economic_cn_ppi",
	"list_entity_related_news":                 "list_entity_related_news",
	"list_etf_constituent_stks":                "list_etf_constituent_stks",
	"list_etf_sub_red_lists":                   "list_etf_sub_red_lists",
	"list_fin_ind_cash_coll_q":                 "list_fin_ind_cash_coll_q",
	"list_fin_ind_cash_collect":                "list_fin_ind_cash_collect",
	"list_fin_ind_operating":                   "list_fin_ind_operating",
	"list_fin_ind_operating_q":                 "list_fin_ind_operating_q",
	"list_fin_ind_profit":                      "list_fin_ind_profit",
	"list_fin_ind_profit_q":                    "list_fin_ind_profit_q",
	"list_fin_ind_profit_ttm":                  "list_fin_ind_profit_ttm",
	"list_fin_ind_solvency":                    "list_fin_ind_solvency",
	"list_fin_ind_solvency_q":                  "list_fin_ind_solvency_q",
	"list_fin_ind_solvency_ttm":                "list_fin_ind_solvency_ttm",
	"list_fund_adj_navs":                       "list_fund_adj_navs",
	"list_fund_adj_quotes":                     "list_fund_adj_quotes",
	"list_fund_all":                            "list_fund_all",
	"list_fund_announcements":                  "list_fund_announcements",
	"list_fund_current_manager_returns":        "list_fund_current_manager_returns",
	"list_fund_daily_quotes":                   "list_fund_daily_quotes",
	"list_fund_dividend_distributions":         "list_fund_dividend_distributions",
	"list_fund_fee_structures":                 "list_fund_fee_structures",
	"list_fund_fin_inds":                       "list_fund_fin_inds",
	"list_fund_fin_inds_q":                     "list_fund_fin_inds_q",
	"list_fund_flow":                           "list_fund_flow",
	"list_fund_hold_industry":                  "list_fund_hold_industry",
	"list_fund_hold_structures":                "list_fund_hold_structures",
	"list_fund_holdings_perf":                  "list_fund_holdings_perf",
	"list_fund_idx_ret_corr":                   "list_fund_idx_ret_corr",
	"list_fund_invest_targets":                 "list_fund_invest_targets",
	"list_fund_margin_trade":                   "list_fund_margin_trade",
	"list_fund_mgr_hist_per":                   "list_fund_mgr_hist_per",
	"list_fund_mgr_perf":                       "list_fund_mgr_perf",
	"list_fund_mgr_returns":                    "list_fund_mgr_returns",
	"list_fund_nav_history":                    "list_fund_nav_history",
	"list_fund_oscillator_indicators":          "list_fund_oscillator_indicators",
	"list_fund_perf_benchmarks":                "list_fund_perf_benchmarks",
	"list_fund_portfolio_asset_holdings":       "list_fund_portfolio_asset_holdings",
	"list_fund_portfolio_bond_holdings":        "list_fund_portfolio_bond_holdings",
	"list_fund_portfolio_stock_holdings":       "list_fund_portfolio_stock_holdings",
	"list_fund_price_volume_indicators":        "list_fund_price_volume_indicators",
	"list_fund_return_rate":                    "list_fund_return_rate",
	"list_fund_share_splits":                   "list_fund_share_splits",
	"list_fund_shares":                         "list_fund_shares",
	"list_fund_strength_trend_indicators":      "list_fund_strength_trend_indicators",
	"list_fund_tech_indicators":                "list_fund_tech_indicators",
	"list_futures_kline_minute":                "list_futures_kline_minute",
	"list_gover_bond_yield":                    "list_gover_bond_yield",
	"list_hk_stock_adjusted_quotes":            "list_hk_stock_adjusted_quotes",
	"list_hk_stock_balance_sheet":              "list_hk_stock_balance_sheet",
	"list_hk_stock_capital_changes":            "list_hk_stock_capital_changes",
	"list_hk_stock_cash_flows":                 "list_hk_stock_cash_flows",
	"list_hk_stock_dividends":                  "list_hk_stock_dividends",
	"list_hk_stock_income_statements":          "list_hk_stock_income_statements",
	"list_hk_stock_oscillator_indicators":      "list_hk_stock_oscillator_indicators",
	"list_hk_stock_price_volume_indicators":    "list_hk_stock_price_volume_indicators",
	"list_hk_stock_strength_trend_indicators":  "list_hk_stock_strength_trend_indicators",
	"list_idu_concept_mappings":                "list_idu_concept_mappings",
	"list_idu_turnover_rates":                  "list_idu_turnover_rates",
	"list_idx_idu_exposure":                    "list_idx_idu_exposure",
	"list_ind_real_quote_v2":                   "list_ind_real_quote_v2",
	"list_index_finance":                       "list_index_finance",
	"list_index_oscillator_indicators":         "list_index_oscillator_indicators",
	"list_index_price_volume_indicators":       "list_index_price_volume_indicators",
	"list_index_quote_barch":                   "list_index_quote_barch",
	"list_index_sample":                        "list_index_sample",
	"list_index_strength_trend_indicators":     "list_index_strength_trend_indicators",
	"list_index_technical_indicators":          "list_index_technical_indicators",
	"list_industries":                          "list_industries",
	"list_industry_etf_mapping":                "list_industry_etf_mapping",
	"list_industry_excess_alph":                "list_industry_excess_alph",
	"list_industry_fin_ttm":                    "list_industry_fin_ttm",
	"list_industry_forecasts":                  "list_industry_forecasts",
	"list_industry_hold_fund":                  "list_industry_hold_fund",
	"list_industry_hold_fund_batch":            "list_industry_hold_fund_batch",
	"list_industry_pros_idx":                   "list_industry_pros_idx",
	"list_industry_prosperity_index":           "list_industry_prosperity_index",
	"list_industry_quote":                      "list_industry_quote",
	"list_industry_rotation":                   "list_industry_rotation",
	"list_industry_val_ind":                    "list_industry_val_ind",
	"list_macro_equity_val":                    "list_macro_equity_val",
	"list_macro_exch_rates":                    "list_macro_exch_rates",
	"list_macro_fiscal_exp":                    "list_macro_fiscal_exp",
	"list_macro_fixed_asset":                   "list_macro_fixed_asset",
	"list_macro_goods_trade":                   "list_macro_goods_trade",
	"list_macro_re_invest":                     "list_macro_re_invest",
	"list_macro_retail_area":                   "list_macro_retail_area",
	"list_macro_rmb_credit":                    "list_macro_rmb_credit",
	"list_macro_soc_fin":                       "list_macro_soc_fin",
	"list_macro_spot_quotes":                   "list_macro_spot_quotes",
	"list_money_market_repo_in":                "list_money_market_repo_in",
	"list_money_supplies":                      "list_money_supplies",
	"list_news":                                "list_news",
	"list_per_share_indicators":                "list_per_share_indicators",
	"list_per_share_indicators_q":              "list_per_share_indicators_q",
	"list_perf_benchmark_quote":                "list_perf_benchmark_quote",
	"list_portfolio_fund_holdings":             "list_portfolio_fund_holdings",
	"list_report_institutions":                 "list_report_institutions",
	"list_report_research":                     "list_report_research",
	"list_report_stock_forecast_ratings":       "list_report_stock_forecast_ratings",
	"list_report_vector-search":                "list_report_vector-search",
	"list_research_sentiment":                  "list_research_sentiment",
	"list_social_financing_sto":                "list_social_financing_sto",
	"list_soctk_strength_trend_indicators":     "list_soctk_strength_trend_indicators",
	"list_stk_balan_sheet_pit":                 "list_stk_balan_sheet_pit",
	"list_stk_balance_sht_ttm":                 "list_stk_balance_sht_ttm",
	"list_stk_consultations":                   "list_stk_consultations",
	"list_stk_dragon_tiger_broke_details":      "list_stk_dragon_tiger_broke_details",
	"list_stk_dupont_analysis":                 "list_stk_dupont_analysis",
	"list_stk_fin_ind_sw_rnk_q":                "list_stk_fin_ind_sw_rnk_q",
	"list_stk_income_state_pit":                "list_stk_income_state_pit",
	"list_stk_tech_signals":                    "list_stk_tech_signals",
	"list_stk_trend_structure":                 "list_stk_trend_structure",
	"list_stk_unwind_signal_de":                "list_stk_unwind_signal_de",
	"list_stock_absorption_mergers":            "list_stock_absorption_mergers",
	"list_stock_adjusted_quotes":               "list_stock_adjusted_quotes",
	"list_stock_all":                           "list_stock_all",
	"list_stock_arbitration_cases":             "list_stock_arbitration_cases",
	"list_stock_audit_opinion":                 "list_stock_audit_opinion",
	"list_stock_balance_sheet":                 "list_stock_balance_sheet",
	"list_stock_balance_sheet_q":               "list_stock_balance_sheet_q",
	"list_stock_block_trades":                  "list_stock_block_trades",
	"list_stock_capital_changes":               "list_stock_capital_changes",
	"list_stock_cash_flows":                    "list_stock_cash_flows",
	"list_stock_cash_flows_pit":                "list_stock_cash_flows_pit",
	"list_stock_cash_flows_q":                  "list_stock_cash_flows_q",
	"list_stock_cash_flows_ttm":                "list_stock_cash_flows_ttm",
	"list_stock_concept_classifications":       "list_stock_concept_classifications",
	"list_stock_core_mgmt_changes":             "list_stock_core_mgmt_changes",
	"list_stock_daily_fund_flows":              "list_stock_daily_fund_flows",
	"list_stock_dcf_result":                    "list_stock_dcf_result",
	"list_stock_dragon_tiger_details":          "list_stock_dragon_tiger_details",
	"list_stock_earnings_bulletins":            "list_stock_earnings_bulletins",
	"list_stock_esg_rating":                    "list_stock_esg_rating",
	"list_stock_executive_shareholding_change": "list_stock_executive_shareholding_change",
	"list_stock_fin_derivative_inds":           "list_stock_fin_derivative_inds",
	"list_stock_fin_derivative_inds_q":         "list_stock_fin_derivative_inds_q",
	"list_stock_fin_derivative_inds_ttm":       "list_stock_fin_derivative_inds_ttm",
	"list_stock_fin_ind_grow_q":                "list_stock_fin_ind_grow_q",
	"list_stock_fin_ind_growth":                "list_stock_fin_ind_growth",
	"list_stock_freeze_details":                "list_stock_freeze_details",
	"list_stock_fund_flow_s":                   "list_stock_fund_flow_s",
	"list_stock_growth_op_revs":                "list_stock_growth_op_revs",
	"list_stock_holder_cnt":                    "list_stock_holder_cnt",
	"list_stock_income_statement_q":            "list_stock_income_statement_q",
	"list_stock_income_statement_ttm":          "list_stock_income_statement_ttm",
	"list_stock_income_statements":             "list_stock_income_statements",
	"list_stock_inst_research":                 "list_stock_inst_research",
	"list_stock_institutional_holdings_stats":  "list_stock_institutional_holdings_stats",
	"list_stock_limit_up_down":                 "list_stock_limit_up_down",
	"list_stock_major_contracts":               "list_stock_major_contracts",
	"list_stock_major_sup_cust":                "list_stock_major_sup_cust",
	"list_stock_management_dirs":               "list_stock_management_dirs",
	"list_stock_margin_trade":                  "list_stock_margin_trade",
	"list_stock_margin_trade_totals":           "list_stock_margin_trade_totals",
	"list_stock_market_ind_dm":                 "list_stock_market_ind_dm",
	"list_stock_offerings":                     "list_stock_offerings",
	"list_stock_op_reviews":                    "list_stock_op_reviews",
	"list_stock_oscillator_indicators":         "list_stock_oscillator_indicators",
	"list_stock_performance_metrics":           "list_stock_performance_metrics",
	"list_stock_pledge_details":                "list_stock_pledge_details",
	"list_stock_price_pattern":                 "list_stock_price_pattern",
	"list_stock_price_volume_indicators":       "list_stock_price_volume_indicators",
	"list_stock_related_transactions":          "list_stock_related_transactions",
	"list_stock_report_schema":                 "list_stock_report_schema",
	"list_stock_repurchase_plans":              "list_stock_repurchase_plans",
	"list_stock_share_adj_factors":             "list_stock_share_adj_factors",
	"list_stock_special_notices":               "list_stock_special_notices",
	"list_stock_strength_trend_indicators":     "list_stock_strength_trend_indicators",
	"list_stock_tender_offers":                 "list_stock_tender_offers",
	"list_stock_top10_circulating_shareh":      "list_stock_top10_circulating_shareh",
	"list_stock_turnover_rates":                "list_stock_turnover_rates",
	"list_stock_unadjusted_quotes":             "list_stock_unadjusted_quotes",
	"list_stock_up_down_list":                  "list_stock_up_down_list",
	"list_stock_val_factors":                   "list_stock_val_factors",
	"list_stock_violation_penalt":              "list_stock_violation_penalt",
	"list_stock_vol_indicators":                "list_stock_vol_indicators",
	"list_stock_volume_price":                  "list_stock_volume_price",
	"list_stocks_dividends":                    "list_stocks_dividends",
	"list_stocks_public_offering_place":        "list_stocks_public_offering_place",
	"list_stocks_rights_issue_res":             "list_stocks_rights_issue_res",
	"list_subscription_redemption_status":      "list_subscription_redemption_status",
	"search":                                   "search",
	"search_announcements":                     "list_announcement_vector-search",
}
