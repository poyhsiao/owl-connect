package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gangtiseBaseURL = "https://openapi.gangtise.com"

type gangtiseCredential struct {
	APIKey    string `json:"apiKey"`
	SecretKey string `json:"secretKey"`
}

type gangtiseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGangtiseExecutor() *gangtiseExecutor {
	return &gangtiseExecutor{client: http.DefaultClient, baseURL: gangtiseBaseURL}
}

var gangtiseDailyKlinePaths = map[string]string{
	"a_share":       "/application/open-quote/kline/daily",
	"hong_kong":     "/application/open-quote/kline-hk/daily",
	"united_states": "/application/open-quote/kline-us/daily",
	"index":         "/application/open-quote/index/kline/daily",
}

var gangtiseFinancialPaths = map[string]map[string]map[string]string{
	"a_share": {
		"income":        {"accumulated": "/application/open-fundamental/financial-report/income-statement/accumulated", "quarterly": "/application/open-fundamental/financial-report/income-statement/quarterly"},
		"balance_sheet": {"accumulated": "/application/open-fundamental/financial-report/balance-sheet/accumulated"},
		"cash_flow":     {"accumulated": "/application/open-fundamental/financial-report/cash-flow-statement/accumulated", "quarterly": "/application/open-fundamental/financial-report/cash-flow-statement/quarterly"},
	},
	"hong_kong": {
		"income":        {"accumulated": "/application/open-fundamental/financial-report/income-statement/hk"},
		"balance_sheet": {"accumulated": "/application/open-fundamental/financial-report/balance-sheet/hk"},
		"cash_flow":     {"accumulated": "/application/open-fundamental/financial-report/cash-flow-statement/hk"},
	},
	"united_states": {
		"income":        {"accumulated": "/application/open-fundamental/financial-report/income-statement/us"},
		"balance_sheet": {"accumulated": "/application/open-fundamental/financial-report/balance-sheet/us"},
		"cash_flow":     {"accumulated": "/application/open-fundamental/financial-report/cash-flow-statement/us"},
	},
}

var gangtiseAnnouncementPaths = map[string]string{
	"a_share":       "/application/open-insight/announcement/getList",
	"hong_kong":     "/application/open-insight/announcement-hk/getList",
	"united_states": "/application/open-insight/announcement-us/getList",
}

func (e *gangtiseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var cred gangtiseCredential
	if strings.TrimSpace(req.Credentials) == "" || json.Unmarshal([]byte(req.Credentials), &cred) != nil ||
		strings.TrimSpace(cred.APIKey) == "" || strings.TrimSpace(cred.SecretKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gangtise Connection credential needs apiKey and secretKey.")
	}
	actionName := strings.TrimPrefix(req.ActionID, "gangtise.")
	if err := gangtiseValidateInput(actionName, req.Input); err != nil {
		return nil, err
	}
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, cred.APIKey), cred.SecretKey)
	}
	loginPayload, err := e.post(ctx, "/application/auth/oauth/open/loginV2", map[string]any{
		"apiKey": strings.TrimSpace(cred.APIKey), "secretKey": strings.TrimSpace(cred.SecretKey),
	}, "")
	if err != nil {
		return nil, redact(err)
	}
	accessToken, _ := gangtiseObject(loginPayload["data"])["accessToken"].(string)
	if strings.TrimSpace(accessToken) == "" {
		return nil, redact(gangtiseError(http.StatusUnauthorized, "Gangtise did not return an access token", "401"))
	}
	auth := accessToken
	if !strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		auth = "Bearer " + auth
	}

	action := actionName
	switch action {
	case "search_securities":
		keyword, err := providers.ProviderInputString(req.Input, "keyword")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"keyword": keyword, "top": 10}
		if cats, ok := req.Input["categories"].([]any); ok {
			body["category"] = cats
		}
		payload, err := e.post(ctx, "/application/open-reference/securities/search", body, auth)
		if err != nil {
			return nil, redact(err)
		}
		list, _ := gangtiseObject(payload["data"])["list"].([]any)
		results := make([]any, 0, len(list))
		for _, item := range list {
			row := gangtiseObject(item)
			code, _ := row["gtsCode"].(string)
			name := gangtiseCleanName(row["gtsName"])
			if code == "" || name == "" {
				continue
			}
			results = append(results, map[string]any{
				"code": code, "name": name,
				"category":   gangtiseNullable(row["category"]),
				"matchScore": row["matchScore"],
			})
		}
		return map[string]any{"results": results}, nil
	case "get_realtime_quotes":
		payload, err := e.post(ctx, "/application/open-quote/quote/realtime", map[string]any{
			"securityList": req.Input["securities"], "fieldList": []string{"securityCode", "tradeDate", "latestPrice"},
		}, auth)
		if err != nil {
			return nil, redact(err)
		}
		return map[string]any{"quotes": gangtiseMatrix(payload["data"])}, nil
	case "get_daily_kline":
		market, err := providers.ProviderInputString(req.Input, "market")
		if err != nil {
			return nil, err
		}
		path, ok := gangtiseDailyKlinePaths[market]
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Gangtise market.")
		}
		payload, err := e.post(ctx, path, gangtiseCompact(map[string]any{
			"securityList": req.Input["securities"], "startDate": req.Input["startDate"],
			"endDate": req.Input["endDate"], "limit": gangtiseInt(req.Input, "limit", 5000),
			"fieldList": []string{"securityCode", "tradeDate", "closePrice"},
		}), auth)
		if err != nil {
			return nil, redact(err)
		}
		return map[string]any{"market": market, "rows": gangtiseMatrix(payload["data"])}, nil
	case "get_minute_kline":
		securities, err := gangtiseRequiredStrings(req.Input, "securities")
		if err != nil {
			return nil, err
		}
		rows := []any{}
		for _, code := range securities {
			payload, err := e.post(ctx, "/application/open-quote/kline/minute", gangtiseCompact(map[string]any{
				"securityCode": code, "startTime": req.Input["startTime"], "endTime": req.Input["endTime"],
				"limit": gangtiseInt(req.Input, "limit", 5000), "fieldList": []string{"securityCode", "tradeTime", "closePrice"},
			}), auth)
			if err != nil {
				return nil, redact(err)
			}
			rows = append(rows, gangtiseMatrix(payload["data"])...)
		}
		return map[string]any{"rows": rows}, nil
	case "get_financial_statements":
		market, err := providers.ProviderInputString(req.Input, "market")
		if err != nil {
			return nil, err
		}
		statement, err := providers.ProviderInputString(req.Input, "statement")
		if err != nil {
			return nil, err
		}
		granularity, err := providers.ProviderInputString(req.Input, "granularity")
		if err != nil {
			return nil, err
		}
		path := gangtiseFinancialPaths[market][statement][granularity]
		if path == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Gangtise does not support %s %s statements for %s", granularity, statement, market)
		}
		securities, err := gangtiseRequiredStrings(req.Input, "securities")
		if err != nil {
			return nil, err
		}
		rows := []any{}
		for _, code := range securities {
			payload, err := e.post(ctx, path, gangtiseCompact(map[string]any{
				"securityCode": code, "startDate": req.Input["startDate"], "endDate": req.Input["endDate"],
				"fiscalYear": req.Input["fiscalYears"], "period": gangtiseStringList(req.Input["periods"], []string{"Q0"}),
				"reportType": gangtiseStringList(req.Input["reportTypes"], []string{"consolidated"}), "fieldList": req.Input["fields"],
			}), auth)
			if err != nil {
				return nil, redact(err)
			}
			for _, row := range gangtiseDynamicMatrix(payload["data"]) {
				if row["securityCode"] == nil {
					row["securityCode"] = code
				}
				rows = append(rows, row)
			}
		}
		return map[string]any{"market": market, "statement": statement, "granularity": granularity, "rows": rows}, nil
	case "get_valuation_metrics":
		securities, err := gangtiseRequiredStrings(req.Input, "securities")
		if err != nil {
			return nil, err
		}
		indicators := gangtiseStringList(req.Input["indicators"], []string{"peTtm", "psTtm", "pbMrq", "peg", "pcfTtm", "em"})
		rows := []any{}
		for _, code := range securities {
			for _, indicator := range indicators {
				payload, err := e.post(ctx, "/application/open-fundamental/valuation-analysis", map[string]any{
					"securityCode": code, "indicator": indicator, "startDate": req.Input["startDate"],
					"endDate": req.Input["endDate"], "limit": gangtiseInt(req.Input, "limit", 2000),
					"fieldList": []string{"value", "percentileRank"},
				}, auth)
				if err != nil {
					return nil, redact(err)
				}
				for _, row := range gangtiseMatrix(payload["data"]) {
					object := map[string]any{"securityCode": code, "indicator": indicator}
					for k, v := range gangtiseObject(row) {
						object[k] = v
					}
					rows = append(rows, object)
				}
			}
		}
		return map[string]any{"rows": rows}, nil
	case "get_earnings_forecast":
		securities, err := gangtiseRequiredStrings(req.Input, "securities")
		if err != nil {
			return nil, err
		}
		fields := gangtiseStringList(req.Input["consensusFields"], []string{"netIncome", "netIncomeYoy", "eps", "pe", "bps", "pb", "peg", "roe", "ps"})
		rows := []any{}
		for _, code := range securities {
			payload, err := e.post(ctx, "/application/open-fundamental/earning-forecast", gangtiseCompact(map[string]any{
				"securityCode": code, "startDate": req.Input["startDate"], "endDate": req.Input["endDate"], "consensusList": fields,
			}), auth)
			if err != nil {
				return nil, redact(err)
			}
			for _, row := range gangtiseDynamicMatrix(payload["data"]) {
				rows = append(rows, row)
			}
		}
		return map[string]any{"rows": rows}, nil
	case "get_main_business_breakdown":
		securities, err := gangtiseRequiredStrings(req.Input, "securities")
		if err != nil {
			return nil, err
		}
		breakdown, err := providers.ProviderInputString(req.Input, "breakdown")
		if err != nil {
			return nil, err
		}
		rows := []any{}
		for _, code := range securities {
			payload, err := e.post(ctx, "/application/open-fundamental/main-business", gangtiseCompact(map[string]any{
				"securityCode": code, "startDate": req.Input["startDate"], "endDate": req.Input["endDate"],
				"breakdown": breakdown, "period": req.Input["period"],
				"fieldList": []string{"businessName", "revenue", "revenuePct", "grossProfit", "grossMargin"},
			}), auth)
			if err != nil {
				return nil, redact(err)
			}
			data := gangtiseObject(payload["data"])
			responseCode := gangtiseText(data["securityCode"])
			if responseCode == "" {
				responseCode = code
			}
			for _, row := range gangtiseMatrix(payload["data"]) {
				entry := map[string]any{"securityCode": responseCode, "securityName": gangtiseNullable(data["securityName"]), "breakdown": breakdown}
				for k, v := range gangtiseObject(row) {
					entry[k] = v
				}
				rows = append(rows, entry)
			}
		}
		return map[string]any{"rows": rows}, nil
	case "get_top_shareholders":
		securities, err := gangtiseRequiredStrings(req.Input, "securities")
		if err != nil {
			return nil, err
		}
		holderType, err := providers.ProviderInputString(req.Input, "holderType")
		if err != nil {
			return nil, err
		}
		rows := []any{}
		for _, code := range securities {
			payload, err := e.post(ctx, "/application/open-fundamental/capital-structure/top-holders", gangtiseCompact(map[string]any{
				"securityCode": code, "holderType": holderType, "startDate": req.Input["startDate"],
				"endDate": req.Input["endDate"], "fiscalYear": req.Input["fiscalYears"],
				"period": gangtiseStringList(req.Input["periods"], []string{"latest"}),
			}), auth)
			if err != nil {
				return nil, redact(err)
			}
			list, _ := gangtiseObject(payload["data"])["list"].([]any)
			for _, item := range list {
				row := gangtiseObject(item)
				rows = append(rows, map[string]any{
					"securityCode": code, "holderType": holderType,
					"reportPeriod": gangtiseNullable(row["reportPeriod"]), "rank": row["rank"],
					"shareholderName": gangtiseNullable(row["shareholderName"]), "shareholderType": gangtiseNullable(row["shareholderType"]),
					"holdingNum": row["holdingNum"], "holdingPct": row["holdingPct"],
					"chgNum": row["chgNum"], "chgPct": row["chgPct"], "shareCategory": gangtiseNullable(row["shareCategory"]),
				})
			}
		}
		return map[string]any{"rows": rows}, nil
	case "get_fund_flow":
		payload, err := e.post(ctx, "/application/open-quote/fund-flow/daily", gangtiseCompact(map[string]any{
			"securityList": req.Input["securities"], "startDate": req.Input["startDate"],
			"endDate": req.Input["endDate"], "limit": gangtiseInt(req.Input, "limit", 5000),
			"fieldList": []string{"tradeDate", "mainInflow", "mainOutflow", "netInflow"},
		}), auth)
		if err != nil {
			return nil, redact(err)
		}
		return map[string]any{"rows": gangtiseMatrix(payload["data"])}, nil
	case "search_company_indicators":
		keyword, err := providers.ProviderInputString(req.Input, "keyword")
		if err != nil {
			return nil, err
		}
		payload, err := e.post(ctx, "/application/open-indicator/EDE/search", map[string]any{
			"keyword": keyword, "limit": gangtiseInt(req.Input, "limit", 20),
		}, auth)
		if err != nil {
			return nil, redact(err)
		}
		data := gangtiseObject(payload["data"])
		raw, _ := payload["data"].([]any)
		if raw == nil {
			raw, _ = data["list"].([]any)
		}
		indicators := []any{}
		for _, item := range raw {
			object := gangtiseObject(item)
			code, _ := object["indicatorCode"].(string)
			name, _ := object["indicatorName"].(string)
			if code == "" || name == "" {
				continue
			}
			indicators = append(indicators, map[string]any{
				"indicatorCode": code, "indicatorName": name,
				"description":   gangtiseNullable(object["description"]),
				"score":         object["score"],
				"scopeList":     gangtiseObjectList(object["scopeList"]),
				"parameterList": gangtiseObjectList(object["parameterList"]),
			})
		}
		return map[string]any{"indicators": indicators}, nil
	case "get_company_indicators":
		mode, err := providers.ProviderInputString(req.Input, "mode")
		if err != nil {
			return nil, err
		}
		if mode == "time_series" {
			if providers.ProviderOptionalString(req.Input, "startDate") == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "startDate is required for time_series.")
			}
			codes, _ := req.Input["indicatorCodes"].([]any)
			securities, _ := req.Input["securities"].([]any)
			if len(codes) > 1 && len(securities) > 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "time_series supports multiple indicators for one security or one indicator for multiple securities.")
			}
		}
		path := "/application/open-indicator/EDE/cross-section"
		body := gangtiseCompact(map[string]any{
			"indicatorCodeList": req.Input["indicatorCodes"], "securityCodeList": req.Input["securities"],
			"date": req.Input["endDate"], "scale": req.Input["scale"],
		})
		if mode == "time_series" {
			path = "/application/open-indicator/EDE/time-series"
			body = gangtiseCompact(map[string]any{
				"indicatorCodeList": req.Input["indicatorCodes"], "securityCodeList": req.Input["securities"],
				"startDate": req.Input["startDate"], "endDate": req.Input["endDate"],
				"calendarType": req.Input["calendarType"], "scale": req.Input["scale"],
			})
		}
		payload, err := e.post(ctx, path, body, auth)
		if err != nil {
			return nil, redact(err)
		}
		block := gangtiseObject(payload["data"])
		rows := gangtiseDynamicMatrix(block["values"])
		return map[string]any{"mode": mode, "rows": rows, "cellCount": len(rows), "estimatedPoints": (len(rows) + 99) / 100 * 5 / 100.0}, nil
	case "search_reports", "search_meeting_summaries", "search_announcements":
		market := providers.ProviderOptionalString(req.Input, "market")
		path := "/application/open-insight/broker-report/getList"
		switch action {
		case "search_meeting_summaries":
			path = "/application/open-insight/summary/v2/getList"
		case "search_announcements":
			path, _ = gangtiseAnnouncementPaths[market]
			if path == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "unsupported Gangtise market.")
			}
		}
		offset := gangtiseInt(req.Input, "offset", 0)
		limit := gangtiseInt(req.Input, "limit", 20)
		body := gangtiseCompact(map[string]any{
			"keyword": req.Input["keyword"], "securityList": req.Input["securities"],
			"startDate": req.Input["startDate"], "endDate": req.Input["endDate"],
			"offset": offset, "limit": limit,
		})
		payload, err := e.post(ctx, path, body, auth)
		if err != nil {
			return nil, redact(err)
		}
		data := gangtiseObject(payload["data"])
		raw, _ := data["list"].([]any)
		if action == "search_meeting_summaries" && raw == nil {
			raw, _ = data["summList"].([]any)
		}
		total := gangtiseInt(req.Input, "total", 0)
		if v, ok := data["total"].(float64); ok {
			total = int(v)
		}
		hasNext := len(raw) == limit
		if data["total"] != nil {
			hasNext = offset+len(raw) < total
		}
		var nextOffset any
		if hasNext {
			nextOffset = offset + len(raw)
		}
		return map[string]any{"results": gangtiseObjectList(raw), "nextOffset": nextOffset, "total": gangtiseNullable(data["total"])}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gangtise.", req.ActionID)
	}
}

func (e *gangtiseExecutor) post(ctx context.Context, path string, body map[string]any, auth string) (map[string]any, error) {
	headers := map[string]string{"accept": "application/json", "content-type": "application/json"}
	if auth != "" {
		headers["Authorization"] = auth
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: e.baseURL + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, err
	}
	payload, decodeErr := providers.ProviderJSONObject(raw, "Gangtise")
	if decodeErr != nil {
		return nil, decodeErr
	}
	code := strings.TrimSpace(gangtiseText(payload["code"]))
	success := status >= 200 && status < 300 && (path == "/application/auth/oauth/open/loginV2" || code == "000000" || code == "200") && payload["status"] != false
	if !success {
		return nil, gangtiseError(status, gangtiseMessage(payload), code)
	}
	return payload, nil
}

func gangtiseError(status int, message, code string) error {
	if message == "" {
		message = "Gangtise request failed"
	}
	switch {
	case status == http.StatusTooManyRequests || code == "999006" || code == "999005":
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func gangtiseMessage(payload map[string]any) string {
	if text := strings.TrimSpace(gangtiseText(payload["msg"])); text != "" {
		return text
	}
	if text := strings.TrimSpace(gangtiseText(payload["message"])); text != "" {
		return text
	}
	return strings.TrimSpace(gangtiseText(gangtiseObject(payload["error"])["message"]))
}

func gangtiseObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	return object
}

func gangtiseText(value any) string {
	text, _ := value.(string)
	return text
}

func gangtiseNullable(value any) any {
	if value == nil {
		return nil
	}
	return value
}

func gangtiseCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func gangtiseInt(input map[string]any, key string, fallback int) int {
	v, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok {
		return fallback
	}
	return v
}

func gangtiseRequiredStrings(input map[string]any, key string) ([]string, error) {
	items, ok := input[key].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", key)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s entries must be non-empty strings.", key)
		}
		out = append(out, strings.TrimSpace(text))
	}
	return out, nil
}

func gangtiseStringList(value any, fallback []string) []string {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return fallback
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}
	return out
}

func gangtiseMatrix(value any) []any {
	items, _ := value.([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		if row, ok := item.([]any); ok {
			out = append(out, row)
		}
	}
	return out
}

func gangtiseDynamicMatrix(value any) []map[string]any {
	items, _ := value.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

func gangtiseObjectList(value any) []any {
	items, _ := value.([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

func gangtiseCleanName(value any) string {
	text := gangtiseText(value)
	for _, tag := range []string{"<em>", "</em>", "<b>", "</b>"} {
		text = strings.ReplaceAll(text, tag, "")
	}
	return strings.TrimSpace(text)
}

func gangtiseValidateInput(action string, input map[string]any) error {
	switch action {
	case "search_securities", "search_company_indicators":
		if _, err := providers.ProviderInputString(input, "keyword"); err != nil {
			return err
		}
	case "get_daily_kline":
		market, err := providers.ProviderInputString(input, "market")
		if err != nil {
			return err
		}
		if _, ok := gangtiseDailyKlinePaths[market]; !ok {
			return contract.Errorf(contract.ErrInvalidInput, "unsupported Gangtise market.")
		}
		if _, err := gangtiseRequiredStrings(input, "securities"); err != nil {
			return err
		}
	case "get_minute_kline", "get_earnings_forecast", "get_valuation_metrics", "get_fund_flow":
		if _, err := gangtiseRequiredStrings(input, "securities"); err != nil {
			return err
		}
	case "get_top_shareholders":
		if _, err := gangtiseRequiredStrings(input, "securities"); err != nil {
			return err
		}
		if _, err := providers.ProviderInputString(input, "holderType"); err != nil {
			return err
		}
	case "get_main_business_breakdown":
		if _, err := gangtiseRequiredStrings(input, "securities"); err != nil {
			return err
		}
		if _, err := providers.ProviderInputString(input, "breakdown"); err != nil {
			return err
		}
	case "get_company_indicators":
		mode, err := providers.ProviderInputString(input, "mode")
		if err != nil {
			return err
		}
		if mode == "time_series" {
			if providers.ProviderOptionalString(input, "startDate") == "" {
				return contract.Errorf(contract.ErrInvalidInput, "startDate is required for time_series.")
			}
			codes, _ := input["indicatorCodes"].([]any)
			securities, _ := input["securities"].([]any)
			if len(codes) > 1 && len(securities) > 1 {
				return contract.Errorf(contract.ErrInvalidInput, "time_series supports multiple indicators for one security or one indicator for multiple securities.")
			}
		}
	case "search_announcements":
		market, err := providers.ProviderInputString(input, "market")
		if err != nil {
			return err
		}
		if _, ok := gangtiseAnnouncementPaths[market]; !ok {
			return contract.Errorf(contract.ErrInvalidInput, "unsupported Gangtise market.")
		}
	case "get_financial_statements":
		market, err := providers.ProviderInputString(input, "market")
		if err != nil {
			return err
		}
		statement, err := providers.ProviderInputString(input, "statement")
		if err != nil {
			return err
		}
		granularity, err := providers.ProviderInputString(input, "granularity")
		if err != nil {
			return err
		}
		if gangtiseFinancialPaths[market][statement][granularity] == "" {
			return contract.Errorf(contract.ErrInvalidInput, "Gangtise does not support %s %s statements for %s", granularity, statement, market)
		}
	default:
		if _, ok := gangtiseActionSet[action]; !ok {
			return contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gangtise.", reqActionID(action))
		}
	}
	return nil
}

var gangtiseActionSet = map[string]bool{
	"search_securities": true, "get_realtime_quotes": true, "get_daily_kline": true,
	"get_minute_kline": true, "get_financial_statements": true, "get_valuation_metrics": true,
	"get_earnings_forecast": true, "get_main_business_breakdown": true, "get_top_shareholders": true,
	"get_fund_flow": true, "search_company_indicators": true, "get_company_indicators": true,
	"search_reports": true, "search_meeting_summaries": true, "search_announcements": true,
}

func reqActionID(action string) string { return "gangtise." + action }
