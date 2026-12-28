package finance

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tushareAPIBaseURL = "https://api.tushare.pro"

type tushareTable struct {
	fields []string
	items  [][]any
}

type tushareAction struct {
	apiName   string
	params    map[string]string
	outputKey string
	fieldMap  map[string]string
	validator func(map[string]any) error
}

var tushareFieldMaps = map[string]map[string]string{
	"stock_basic": {
		"ts_code": "tsCode", "symbol": "symbol", "name": "name", "area": "area",
		"industry": "industry", "market": "market", "exchange": "exchange",
		"list_status": "listStatus", "list_date": "listDate", "delist_date": "delistDate", "is_hs": "isHs",
	},
	"trade_cal": {
		"exchange": "exchange", "cal_date": "calDate", "is_open": "isOpen", "pretrade_date": "pretradeDate",
	},
	"daily": {
		"ts_code": "tsCode", "trade_date": "tradeDate", "open": "open", "high": "high",
		"low": "low", "close": "close", "pre_close": "preClose", "change": "change",
		"pct_chg": "pctChg", "vol": "vol", "amount": "amount",
	},
	"daily_basic": {
		"ts_code": "tsCode", "trade_date": "tradeDate", "close": "close",
		"turnover_rate": "turnoverRate", "turnover_rate_f": "turnoverRateF", "volume_ratio": "volumeRatio",
		"pe": "pe", "pe_ttm": "peTtm", "pb": "pb", "ps": "ps", "ps_ttm": "psTtm",
		"dv_ratio": "dvRatio", "dv_ttm": "dvTtm", "total_share": "totalShare",
		"float_share": "floatShare", "free_share": "freeShare", "total_mv": "totalMv", "circ_mv": "circMv",
	},
	"adj_factor": {
		"ts_code": "tsCode", "trade_date": "tradeDate", "adj_factor": "adjFactor",
	},
	"stk_holdertrade": {
		"ts_code": "tsCode", "ann_date": "announcementDate", "holder_name": "holderName",
		"holder_type": "holderType", "in_de": "tradeType", "change_vol": "changeVolume",
		"change_ratio": "changeRatio", "after_share": "sharesAfterChange", "after_ratio": "ratioAfterChange",
		"avg_price": "averagePrice", "total_share": "totalShares", "begin_date": "beginDate", "close_date": "closeDate",
	},
}

var tushareActions = map[string]tushareAction{
	"tushare.query_data":             {apiName: ""},
	"tushare.list_stocks":            {apiName: "stock_basic", params: map[string]string{"exchange": "exchange", "list_status": "listStatus", "is_hs": "isHs"}, outputKey: "stocks", fieldMap: tushareFieldMaps["stock_basic"]},
	"tushare.get_trade_calendar":     {apiName: "trade_cal", params: map[string]string{"exchange": "exchange", "start_date": "startDate", "end_date": "endDate", "is_open": "isOpen"}, outputKey: "calendar", fieldMap: tushareFieldMaps["trade_cal"]},
	"tushare.get_daily_quotes":       {apiName: "daily", params: map[string]string{"ts_code": "tsCode", "trade_date": "tradeDate", "start_date": "startDate", "end_date": "endDate"}, outputKey: "quotes", fieldMap: tushareFieldMaps["daily"], validator: tushareDatedInput},
	"tushare.get_daily_basic":        {apiName: "daily_basic", params: map[string]string{"ts_code": "tsCode", "trade_date": "tradeDate", "start_date": "startDate", "end_date": "endDate"}, outputKey: "dailyBasics", fieldMap: tushareFieldMaps["daily_basic"], validator: tushareDatedInput},
	"tushare.get_adjustment_factors": {apiName: "adj_factor", params: map[string]string{"ts_code": "tsCode", "trade_date": "tradeDate", "start_date": "startDate", "end_date": "endDate"}, outputKey: "adjustmentFactors", fieldMap: tushareFieldMaps["adj_factor"], validator: tushareDatedInput},
	"tushare.get_shareholder_trades": {apiName: "stk_holdertrade", params: map[string]string{"ts_code": "tsCode", "ann_date": "announcementDate", "start_date": "startDate", "end_date": "endDate", "trade_type": "tradeType", "holder_type": "holderType"}, outputKey: "shareholderTrades", fieldMap: tushareFieldMaps["stk_holdertrade"], validator: tushareShareholderInput},
}

type TushareExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTushareExecutor() *TushareExecutor {
	return &TushareExecutor{client: http.DefaultClient, baseURL: tushareAPIBaseURL}
}

func (e *TushareExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action, ok := tushareActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Tushare", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID == "tushare.query_data" {
		if _, err := providers.ProviderInputString(input, "apiName"); err != nil {
			return nil, err
		}
	}
	if action.validator != nil {
		if err := action.validator(input); err != nil {
			return nil, err
		}
	}
	body := map[string]any{"token": secret, "params": map[string]any{}, "api_name": action.apiName}
	params := map[string]any{}
	if req.ActionID == "tushare.query_data" {
		body["api_name"] = input["apiName"]
		if value, ok := input["params"]; ok && value != nil {
			record, isObject := value.(map[string]any)
			if !isObject {
				return nil, contract.Errorf(contract.ErrInvalidInput, "params must be an object.")
			}
			params = record
		}
		if value, ok := input["fields"]; ok && value != nil {
			switch typed := value.(type) {
			case string:
				if strings.TrimSpace(typed) != "" {
					body["fields"] = strings.TrimSpace(typed)
				}
			case []any:
				fields := make([]string, 0, len(typed))
				for _, item := range typed {
					field, isString := item.(string)
					if !isString || strings.TrimSpace(field) == "" {
						return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be a string or an array of strings.")
					}
					fields = append(fields, field)
				}
				if len(fields) > 0 {
					body["fields"] = strings.Join(fields, ",")
				}
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be a string or an array of strings.")
			}
		}
	} else {
		for upstream, field := range action.params {
			if value, ok := input[field]; ok && value != nil {
				params[upstream] = value
			}
		}
		fields := make([]string, 0, len(action.fieldMap))
		for field := range action.fieldMap {
			fields = append(fields, field)
		}
		sort.Strings(fields)
		body["fields"] = strings.Join(fields, ",")
	}
	body["params"] = params

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + "/",
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(tushareStatusError(status, providers.ProviderJSONErrorMessage(raw, "msg", "message", "error")), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok || parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Tushare returned invalid JSON."), secret)
	}
	if code, valid := providers.ProviderInteger(record["code"]); valid && code != 0 {
		return nil, providers.ProviderRedactError(tushareAPIError(code, providers.ProviderJSONErrorMessage(raw, "msg", "message", "error")), secret)
	}
	table, err := tushareTableData(record["data"])
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	result := map[string]any{"requestId": tushareStringOrEmpty(record["request_id"]), "message": tushareNullableString(record["msg"])}
	if req.ActionID == "tushare.query_data" {
		result["fields"] = table.fields
		result["items"] = table.items
		result["rows"] = tushareRows(table, nil)
	} else {
		result[action.outputKey] = tushareRows(table, action.fieldMap)
	}
	return result, nil
}

func tushareDatedInput(input map[string]any) error {
	has := func(key string) bool {
		value := providers.ProviderStringValue(input[key])
		return strings.TrimSpace(value) != ""
	}
	if has("tsCode") || has("tradeDate") || (has("startDate") && has("endDate")) {
		return nil
	}
	return contract.Errorf(contract.ErrInvalidInput, "requires tsCode, tradeDate, or startDate and endDate")
}

func tushareShareholderInput(input map[string]any) error {
	has := func(key string) bool {
		_, ok := input[key]
		return ok && input[key] != nil
	}
	start, end := has("startDate"), has("endDate")
	if (has("tsCode") || has("announcementDate") || (start && end)) && start == end {
		return nil
	}
	return contract.Errorf(contract.ErrInvalidInput, "get_shareholder_trades requires tsCode, announcementDate, or both startDate and endDate")
}

func tushareTableData(value any) (tushareTable, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return tushareTable{}, providers.ProviderStatusError(http.StatusBadGateway, "Tushare response data must be an object.")
	}
	rawFields, ok := record["fields"].([]any)
	if !ok {
		return tushareTable{}, providers.ProviderStatusError(http.StatusBadGateway, "Tushare response data.fields must be an array.")
	}
	fields := make([]string, 0, len(rawFields))
	for _, item := range rawFields {
		field, ok := item.(string)
		if !ok {
			return tushareTable{}, providers.ProviderStatusError(http.StatusBadGateway, "Tushare response data.fields must contain strings.")
		}
		fields = append(fields, field)
	}
	rawItems, ok := record["items"].([]any)
	if !ok {
		return tushareTable{}, providers.ProviderStatusError(http.StatusBadGateway, "Tushare response data.items must be an array.")
	}
	items := make([][]any, 0, len(rawItems))
	for _, item := range rawItems {
		row, ok := item.([]any)
		if !ok {
			return tushareTable{}, providers.ProviderStatusError(http.StatusBadGateway, "Tushare response data.items must be arrays.")
		}
		items = append(items, row)
	}
	return tushareTable{fields: fields, items: items}, nil
}

func tushareRows(table tushareTable, fieldMap map[string]string) []map[string]any {
	rows := make([]map[string]any, 0, len(table.items))
	for _, item := range table.items {
		row := map[string]any{}
		for index, field := range table.fields {
			if index < len(item) {
				row[field] = item[index]
			} else {
				row[field] = nil
			}
		}
		if fieldMap == nil {
			rows = append(rows, row)
			continue
		}
		mapped := map[string]any{}
		for source, target := range fieldMap {
			mapped[target] = row[source]
		}
		rows = append(rows, mapped)
	}
	return rows
}

func tushareStringOrEmpty(value any) string {
	text, _ := value.(string)
	return text
}

func tushareNullableString(value any) any {
	if value == nil {
		return nil
	}
	text, ok := value.(string)
	if !ok {
		return providers.ProviderStringValue(value)
	}
	return text
}

func tushareStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func tushareAPIError(code int, message string) error {
	if code == 40101 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if code == 2003 || code == 2004 || strings.Contains(message, "频率超限") {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(http.StatusBadGateway, "Tushare request failed: "+message)
}
