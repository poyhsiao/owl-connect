package finance

import "app/services/contract"

func tongdaxinNamedToolCall(action string, input map[string]any) (string, map[string]any, error) {
	get := func(key string) any {
		value := input[key]
		if value == nil {
			return nil
		}
		if text, ok := value.(string); ok && text == "" {
			return nil
		}
		return value
	}
	pairs := func(values ...any) map[string]any {
		out := map[string]any{}
		for i := 0; i+1 < len(values); i += 2 {
			key, _ := values[i].(string)
			if values[i+1] != nil {
				out[key] = values[i+1]
			}
		}
		return out
	}
	boolFlag := func(key string) any {
		value, ok := input[key].(bool)
		if !ok {
			return nil
		}
		if value {
			return "1"
		}
		return "0"
	}
	lookup := func(key string, allowed map[string]string) (any, error) {
		value, _ := get(key).(string)
		if value == "" {
			return nil, nil
		}
		mapped, ok := allowed[value]
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Tongdaxin %s: %s", key, value)
		}
		return mapped, nil
	}
	screen := func(rang string) (string, map[string]any) {
		return "tdx_screener", pairs("message", get("criteria"), "rang", rang, "pageNo", get("page"), "pageSize", get("pageSize"))
	}
	wenda := func(name string) (string, map[string]any) {
		return name, pairs(
			"query", get("query"), "name", get("name"), "symbol", get("symbol"),
			"bdate", get("startDate"), "edate", get("endDate"),
			"keywords", get("keywords"), "desc", get("context"),
		)
	}
	f10 := func(entry string, extra ...any) (string, map[string]any, error) {
		args := pairs("entry", entry, "code", get("code"))
		for i := 0; i+1 < len(extra); i += 2 {
			key, _ := extra[i].(string)
			if extra[i+1] != nil {
				args[key] = extra[i+1]
			}
		}
		return "tdx_api_data", args, nil
	}
	section := func(key string, allowed map[string]string, label string) (any, error) {
		value, _ := get(key).(string)
		if value == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Tongdaxin %s section: %s", label, value)
		}
		mapped, ok := allowed[value]
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Tongdaxin %s section: %s", label, value)
		}
		return mapped, nil
	}

	lookupRanges := map[string]string{
		"A_SHARE": "AG", "HK_STOCK": "HK-GP", "HK_FUND": "HK-JJ", "FUND": "JJ",
		"US_STOCK": "MG-GP", "INDEX": "ZS", "FUTURES": "QH", "OPTION": "QQ",
	}
	indicatorRanges := map[string]string{"A_SHARE": "AG", "INDEX": "ZS", "FUND": "JJ"}
	screenRanges := map[string]string{
		"screen_stocks": "AG", "screen_hk_stocks": "HK-GP", "screen_funds": "JJ",
		"screen_indices": "ZS", "screen_fund_managers": "ZG-JJJL",
	}
	klinePeriods := map[string]string{
		"5_SECONDS": "12", "1_MINUTE": "7", "5_MINUTES": "0", "15_MINUTES": "1",
		"30_MINUTES": "2", "1_HOUR": "3", "DAILY": "4", "WEEKLY": "5",
		"MONTHLY": "6", "QUARTERLY": "10", "YEARLY": "11",
	}
	adjustments := map[string]string{"NONE": "0", "FORWARD": "1", "BACKWARD": "2"}
	companyProfile := map[string][2]string{
		"OVERVIEW":             {"TdxSharePCCW.tdxf10_gg_zxts", "gsgy"},
		"BASIC_INFORMATION":    {"TdxSharePCCW.tdxf10_gg_gsgk", "0"},
		"ISSUANCE_AND_TRADING": {"TdxSharePCCW.tdxf10_gg_gsgk", "8"},
		"EXECUTIVES":           {"TdxSharePCCW.tdxf10_gg_gsgk", "20"},
		"AFFILIATES":           {"TdxSharePCCW.tdxf10_gg_gsgk", "3"},
		"EMPLOYEE_STRUCTURE":   {"TdxSharePCCW.tdxf10_gg_gsgk", "4"},
		"EMPLOYEE_EFFICIENCY":  {"TdxSharePCCW.tdxf10_gg_gsgk", "5"},
	}
	shareholderSections := map[string]string{
		"CONTROLLING_SHAREHOLDER": "kggd", "SHAREHOLDER_COUNT": "gdrs",
		"SHAREHOLDER_COUNT_RANK": "thygdrs", "TOP_FLOAT_SHAREHOLDERS": "ltgd",
		"TOP_SHAREHOLDERS": "sdgdbgq",
	}
	dividendSections := map[string]string{
		"OVERVIEW": "pxmz", "DIVIDEND_CHART": "fh_zzt", "RIGHTS_ISSUE_PLAN": "pf",
		"PLACEMENT_DETAIL": "zfpg", "REFINANCING_PLAN": "zf",
		"PAYOUT_HISTORY": "fhlszs_glzfl", "YIELD_HISTORY": "fhlszs_gxl",
		"PAYOUT_RANK": "fhpm_glzfl", "YIELD_RANK": "fhpm_gxl",
		"CASH_FINANCING_RATIO_RANK": "fhpm_pxrzb",
	}
	shareCapitalSections := map[string]string{
		"STRUCTURE": "gbjg", "CHANGES": "gbbd", "RESTRICTED_UNLOCKS": "xslt", "STOCK_BUYBACK": "gphg",
	}
	hotTopicSections := map[string]string{
		"BOARD_FAMILY": "zttzbkz", "THEME_LIBRARY": "zttzztk",
		"EVENT_DRIVEN": "sjcd", "INFORMATION_OVERVIEW": "xxmmg",
	}
	hkFinancialSections := map[string]string{
		"INCOME_STATEMENT": "1", "BALANCE_SHEET": "2", "CASH_FLOW_STATEMENT": "3",
	}

	switch action {
	case "lookup_security":
		rang, err := lookup("market", lookupRanges)
		if err != nil {
			return "", nil, err
		}
		return "tdx_lookup_stock", pairs("query", get("query"), "range", rang), nil
	case "get_quotes":
		return "tdx_quotes", pairs(
			"code", get("code"), "setcode", get("marketCode"), "bspNum", get("orderBookDepth"),
			"hasProInfo", boolFlag("includeProfessionalData"), "hasCwInfo", boolFlag("includeFinancialData"),
			"hasStatInfo", boolFlag("includeStatistics"), "statParam", get("statisticParameter"),
		), nil
	case "get_kline":
		period, err := lookup("period", klinePeriods)
		if err != nil {
			return "", nil, err
		}
		adjustment, err := lookup("adjustment", adjustments)
		if err != nil {
			return "", nil, err
		}
		return "tdx_kline", pairs(
			"code", get("code"), "setcode", get("marketCode"), "period", period,
			"wantNum", get("count"), "startxh", get("offset"), "tqFlag", adjustment,
			"hasIpoPrice", boolFlag("includeIpoPrice"),
		), nil
	case "query_indicators":
		rang, err := lookup("market", indicatorRanges)
		if err != nil {
			return "", nil, err
		}
		return "tdx_indicator_select", pairs("message", get("query"), "rang", rang), nil
	case "screen_stocks", "screen_hk_stocks", "screen_funds", "screen_indices", "screen_fund_managers":
		name, args := screen(screenRanges[action])
		return name, args, nil
	case "search_news":
		name, args := wenda("wenda_news_query")
		return name, args, nil
	case "search_announcements":
		name, args := wenda("wenda_notice_query")
		return name, args, nil
	case "search_reports":
		name, args := wenda("wenda_report_query")
		return name, args, nil
	case "query_macro_data":
		return "wenda_macro_query", pairs("query", get("query")), nil
	case "get_financial_statements":
		reportTag := "00101"
		if input["reportView"] == "SINGLE_QUARTER" {
			reportTag = "00102"
		}
		statement, _ := get("statement").(string)
		switch statement {
		case "INCOME_STATEMENT":
			return f10("TdxShareCW.ph_agf10_cw_lyb", "fixedTag", reportTag)
		case "BALANCE_SHEET":
			return f10("TdxShareCW.ph_agf10_cw_zcfzb")
		case "CASH_FLOW_STATEMENT":
			return f10("TdxShareCW.ph_agf10_cw_xjllb", "fixedTag", reportTag)
		default:
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Tongdaxin financial statement section: %s", statement)
		}
	case "get_company_profile":
		name, _ := get("section").(string)
		route, ok := companyProfile[name]
		if !ok {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Tongdaxin company profile section: %s", name)
		}
		return f10(route[0], "fixedTag", route[1])
	case "get_shareholder_research":
		tag, err := section("section", shareholderSections, "shareholder research")
		if err != nil {
			return "", nil, err
		}
		return f10("TdxSharePCCW.tdxf10_gg_gdyj", "fixedTag", tag, "pageNo", get("page"), "pageSize", get("pageSize"))
	case "get_institutional_holdings":
		return tongdaxinInstitutionalHoldings(get)
	case "get_capital_and_trading_data":
		return tongdaxinCapitalAndTrading(get)
	case "get_dividends_and_financing":
		tag, err := section("section", dividendSections, "dividends and financing")
		if err != nil {
			return "", nil, err
		}
		return f10("TdxSharePCCW.tdxf10_gg_fhrz", "fixedTag", tag)
	case "get_share_capital":
		tag, err := section("section", shareCapitalSections, "share capital")
		if err != nil {
			return "", nil, err
		}
		return f10("TdxSharePCCW.tdxf10_gg_gbjg", "fixedTag", tag)
	case "get_valuation_and_ranking":
		return tongdaxinValuationAndRanking(get)
	case "get_board_and_industry_data":
		return tongdaxinBoardAndIndustry(get)
	case "get_hot_topics":
		tag, err := section("section", hotTopicSections, "hot topics")
		if err != nil {
			return "", nil, err
		}
		return f10("TdxSharePCCW.tdxf10_gg_rdtc", "fixedTag", tag)
	case "get_hk_financials":
		tag, err := section("statement", hkFinancialSections, "HK financials")
		if err != nil {
			return "", nil, err
		}
		return f10("TdxSharePCCW.skef10_hk_cwfx", "fixedTag", tag)
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action tongdaxin.%s is not supported.", action)
	}
}

type tongdaxinGetter func(string) any

func tongdaxinInstitutionalHoldings(get tongdaxinGetter) (string, map[string]any, error) {
	name, _ := get("section").(string)
	switch name {
	case "AVAILABLE_DATES":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_comreq", "code": get("code"), "fixedTag": "jgcg", "pageNo": get("page"), "pageSize": get("pageSize")}, nil
	case "SUMMARY":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_gdyj", "code": get("code"), "fixedTag": "jgcg", "pageNo": get("page"), "pageSize": get("pageSize")}, nil
	case "OVERVIEW":
		return "tdx_api_data", map[string]any{
			"entry": "TdxSharePCCW.tdxf10_gg_gdyj", "fixedTag": "jgcgz",
			"code": get("code"), "pageNo": get("page"), "pageSize": get("pageSize"),
			"reportDate": get("reportDate"),
		}, nil
	case "DETAIL":
		return "tdx_api_data", map[string]any{
			"entry": "TdxSharePCCW.tdxf10_gg_gdyj_jgcgmx", "code": get("code"),
			"pageNo": get("page"), "pageSize": get("pageSize"), "reportDate": get("reportDate"),
			"sortType": get("sort"), "typeValue": get("institutionType"),
		}, nil
	case "NORTHBOUND_FUNDS":
		return "tdx_api_data", map[string]any{
			"entry": "TdxSharePCCW.tdxf10_gg_zlcc", "code": get("code"),
			"pageNo": get("page"), "pageSize": get("pageSize"), "fixedTag": "bszj", "date": get("date"),
		}, nil
	case "PRICE_COMPARISON":
		return "tdx_api_data", map[string]any{
			"entry": "TdxShareCW.ph_agf10_gbgd_jgcc", "code": get("code"),
			"pageNo": get("page"), "pageSize": get("pageSize"), "queryKey": "00101", "compareFlag": get("comparison"),
		}, nil
	default:
		return "", nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Tongdaxin institutional holdings section: %s", name)
	}
}

func tongdaxinCapitalAndTrading(get tongdaxinGetter) (string, map[string]any, error) {
	code := get("code")
	switch get("section") {
	case "CAPITAL_FLOW":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_jyds", "code": code, "fixedTag": "zjlx"}, nil
	case "NORTHBOUND_FUNDS":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_zlcc", "code": code, "fixedTag": "bszj", "date": get("date")}, nil
	case "BLOCK_TRADE":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_jyds", "code": code, "fixedTag": "dzjy", "extra": get("date")}, nil
	case "BLOCK_TRADE_INTENTION":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_jyds", "code": code, "fixedTag": "yxsbxx"}, nil
	case "MARGIN_TRADING":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_jyds", "code": code, "fixedTag": "rzrq"}, nil
	case "REFINANCING":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_jyds", "code": code, "fixedTag": "zrq"}, nil
	case "LIMIT_UP_ANALYSIS":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_jyds", "code": code, "fixedTag": "ztfx"}, nil
	case "LIMIT_DOWN_ANALYSIS":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.tdxf10_gg_jyds", "code": code, "fixedTag": "dtfx"}, nil
	case "SHAREHOLDER_CHANGE":
		return "tdx_api_data", map[string]any{
			"entry": "TdxSharePCCW.tdxf10_gg_gdyj", "code": code, "fixedTag": "cgbd",
			"beginDate": get("startDate"), "endDate": get("endDate"),
			"pageNo": get("page"), "pageSize": get("pageSize"),
		}, nil
	case "TOP_SHAREHOLDER_DETAIL":
		return "tdx_api_data", map[string]any{
			"mode": "code-sort-report-type-click-page", "entry": "TdxSharePCCW.tdxf10_gg_gdyj_jgcgmx",
			"code": code, "reportDate": get("reportDate"), "sortType": get("sort"),
			"typeValue": get("shareholderType"), "clickIndex": get("selectedIndex"),
			"pageNo": get("page"), "pageSize": get("pageSize"),
			"responseTransform": map[string]any{"kind": "preset", "preset": "top_shareholder_detail"},
		}, nil
	default:
		return "", nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Tongdaxin capital and trading section: %v", get("section"))
	}
}

func tongdaxinValuationAndRanking(get tongdaxinGetter) (string, map[string]any, error) {
	switch get("section") {
	case "VALUATION_HISTORY":
		return "tdx_api_data", map[string]any{
			"entry": "TdxShareCW.ph_agf10_gzfx", "code": get("code"),
			"extraOne": get("timeRange"), "extraTwo": get("valuationMetric"),
		}, nil
	case "INDUSTRY_FINANCIAL_RANK":
		return "tdx_api_data", map[string]any{
			"entry": "TdxShareCW.ph_agf10_hypm", "code": get("code"), "queryKey": "00102", "extra": get("reportDate"),
		}, nil
	case "INDUSTRY_VALUATION_RANK":
		return "tdx_api_data", map[string]any{
			"entry": "TdxShareCW.ph_agf10_hypm", "code": get("code"), "queryKey": "00105", "extra": get("reportDate"),
		}, nil
	case "FINANCIAL_SECTOR_INDICATORS":
		return "tdx_api_data", map[string]any{
			"entry": "TdxShareCW.ph_agf10_cw_zxzbxq", "code": get("code"), "extra": get("reportDate"),
		}, nil
	case "BOARD_RELATIVE_VALUATION":
		return "tdx_api_data", map[string]any{
			"entry": "TdxSharePCCW.skef10_hy_hydw_gzsppm", "queryType": "01",
			"targetCode": get("boardCode"), "stockCode": get("code"),
		}, nil
	case "BOARD_HISTORY_VALUATION":
		return "tdx_api_data", map[string]any{
			"entry": "TdxSharePCCW.skef10_hy_hydw_gzsppm", "queryType": "02",
			"targetCode": get("boardCode"), "stockCode": "",
		}, nil
	default:
		return "", nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Tongdaxin valuation and ranking section: %v", get("section"))
	}
}

func tongdaxinBoardAndIndustry(get tongdaxinGetter) (string, map[string]any, error) {
	code := get("code")
	board := func(branch string, timeType any) (string, map[string]any, error) {
		return "tdx_api_data", map[string]any{
			"entry": "TdxSharePCCW.skef10_bk_cpbd_jczl", "code": code, "branch": branch, "timeType": timeType,
		}, nil
	}
	switch get("section") {
	case "BOARD_BASIC_INFORMATION":
		return board("001", "")
	case "BOARD_DETAIL":
		return board("002", "")
	case "BOARD_STAGE_RETURN":
		period := get("period")
		if period == nil {
			period = "1m"
		}
		return board("003", period)
	case "BOARD_MARKET_STATISTICS":
		return board("004", "")
	case "INDUSTRY_CHAIN":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.cfg_tk_gethy", "industryCode": code}, nil
	case "INDUSTRY_IMPORTANT_EVENTS":
		return "tdx_api_data", map[string]any{"entry": "TdxSharePCCW.skef10_hy_zxdt_hyzysj", "industryCode": code, "title": get("title")}, nil
	default:
		return "", nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Tongdaxin board and industry section: %v", get("section"))
	}
}
