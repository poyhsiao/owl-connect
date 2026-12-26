package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	nasdaqAPIBaseURL      = "https://data.nasdaq.com/api/v3"
	nasdaqDividendColumns = "ticker,dimension,calendardate,datekey,dps,divyield,payoutratio,ncfdiv"
	nasdaqQuoteColumns    = "ticker,date,open,high,low,close,volume,dividend,split"
)

var nasdaqActionNames = map[string]bool{
	"nasdaq.get_analyst_ratings":    true,
	"nasdaq.get_datatable":          true,
	"nasdaq.get_datatable_metadata": true,
	"nasdaq.get_dividend_history":   true,
	"nasdaq.get_end_of_day_quote":   true,
	"nasdaq.get_real_time_quote":    true,
	"nasdaq.get_table_row":          true,
}

type nasdaqExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNasdaqExecutor() *nasdaqExecutor {
	return &nasdaqExecutor{client: http.DefaultClient, baseURL: nasdaqAPIBaseURL}
}

func (e *nasdaqExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nasdaqActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Nasdaq Data Link")
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "nasdaq.get_datatable_metadata":
		code, err := nasdaqDatatableCode(req.Input["datatableCode"])
		if err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, apiKey, "/datatables/"+nasdaqPath(code)+"/metadata.json", url.Values{})
		if err != nil {
			return nil, err
		}
		record, err := nasdaqObject(payload, "response")
		if err != nil {
			return nil, err
		}
		datatable, err := nasdaqObject(record["datatable"], "datatable")
		if err != nil {
			return nil, err
		}
		columns, err := nasdaqColumns(datatable["columns"])
		if err != nil {
			return nil, err
		}
		filters, err := nasdaqStringList(datatable["filters"], "datatable.filters")
		if err != nil {
			return nil, err
		}
		primaryKey, err := nasdaqStringList(datatable["primary_key"], "datatable.primary_key")
		if err != nil {
			return nil, err
		}
		status, err := nasdaqObject(datatable["status"], "datatable.status")
		if err != nil {
			return nil, err
		}
		result := map[string]any{
			"vendorCode":    datatable["vendor_code"],
			"datatableCode": datatable["datatable_code"],
			"name":          datatable["name"],
			"description":   nasdaqNullableString(datatable["description"]),
			"columns":       columns,
			"filters":       filters,
			"primaryKey":    primaryKey,
			"premium":       datatable["premium"],
			"status": map[string]any{
				"status":          nasdaqNullableString(status["status"]),
				"expectedAt":      nasdaqNullableString(status["expected_at"]),
				"refreshedAt":     nasdaqNullableString(status["refreshed_at"]),
				"updateFrequency": nasdaqNullableString(status["update_frequency"]),
			},
		}
		if version, ok := datatable["data_version"].(map[string]any); ok {
			result["dataVersion"] = map[string]any{
				"code":        version["code"],
				"default":     version["default"],
				"description": nasdaqNullableString(version["description"]),
			}
		} else {
			result["dataVersion"] = nil
		}
		return result, nil

	case "nasdaq.get_datatable":
		code, err := nasdaqDatatableCode(req.Input["datatableCode"])
		if err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, apiKey, "/datatables/"+nasdaqPath(code)+".json", url.Values{"qopts.export": {"true"}})
		if err != nil {
			return nil, err
		}
		record, err := nasdaqObject(payload, "response")
		if err != nil {
			return nil, err
		}
		bulk, err := nasdaqObject(record["datatable_bulk_download"], "datatable_bulk_download")
		if err != nil {
			return nil, err
		}
		file, err := nasdaqObject(bulk["file"], "datatable_bulk_download.file")
		if err != nil {
			return nil, err
		}
		result := map[string]any{
			"file": map[string]any{
				"link":             nasdaqNullableString(file["link"]),
				"status":           file["status"],
				"dataSnapshotTime": nasdaqNullableString(file["data_snapshot_time"]),
			},
			"datatable": nil,
		}
		if datatable, ok := bulk["datatable"].(map[string]any); ok {
			result["datatable"] = map[string]any{"lastRefreshedTime": nasdaqNullableString(datatable["last_refreshed_time"])}
		}
		return result, nil

	case "nasdaq.get_table_row":
		code, err := nasdaqRowDatatableCode(req.Input)
		if err != nil {
			return nil, err
		}
		filterColumn, err := providers.ProviderInputString(req.Input, "filterColumnName")
		if err != nil {
			return nil, err
		}
		filterValue, err := providers.ProviderInputString(req.Input, "filterColumnValue")
		if err != nil {
			return nil, err
		}
		query := url.Values{filterColumn: {filterValue}}
		if err := nasdaqAddQueryOptions(query, req.Input, false); err != nil {
			return nil, err
		}
		return e.queryDatatable(ctx, apiKey, code, query)

	case "nasdaq.get_dividend_history":
		ticker, err := providers.ProviderInputString(req.Input, "ticker")
		if err != nil {
			return nil, err
		}
		query := url.Values{"ticker": {ticker}, "dimension": {"ARQ"}}
		if date := providers.ProviderOptionalString(req.Input, "date"); date != "" {
			query.Set("datekey", date)
		}
		if err := nasdaqAddQueryOptions(query, req.Input, true); err != nil {
			return nil, err
		}
		if !query.Has("qopts.columns") {
			query.Set("qopts.columns", nasdaqDividendColumns)
		}
		return e.queryDatatable(ctx, apiKey, "SHARADAR/SF1", query)

	case "nasdaq.get_analyst_ratings":
		symbol, err := providers.ProviderInputString(req.Input, "symbol")
		if err != nil {
			return nil, err
		}
		ratings, err := e.queryDatatable(ctx, apiKey, "ZACKS/AR", url.Values{"ticker": {symbol}})
		if err != nil {
			return nil, err
		}
		targets, err := e.queryDatatable(ctx, apiKey, "ZACKS/TP", url.Values{"ticker": {symbol}})
		if err != nil {
			return nil, err
		}
		return map[string]any{"analystRatings": ratings, "targetPrices": targets}, nil

	case "nasdaq.get_end_of_day_quote", "nasdaq.get_real_time_quote":
		ticker, err := providers.ProviderInputString(req.Input, "ticker")
		if err != nil {
			return nil, err
		}
		query := url.Values{"ticker": {ticker}, "qopts.columns": {nasdaqQuoteColumns}}
		if dateGte := providers.ProviderOptionalString(req.Input, "dateGte"); dateGte != "" {
			query.Set("date.gte", dateGte)
		}
		if dateLte := providers.ProviderOptionalString(req.Input, "dateLte"); dateLte != "" {
			query.Set("date.lte", dateLte)
		}
		if err := nasdaqAddQueryOptions(query, req.Input, false); err != nil {
			return nil, err
		}
		result, err := e.queryDatatable(ctx, apiKey, "QUOTEMEDIA/PRICES", query)
		if err != nil {
			return nil, err
		}
		rows, _ := result.(map[string]any)["rows"].([]map[string]any)
		quotes := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			quotes = append(quotes, map[string]any{
				"ticker":   row["ticker"],
				"date":     row["date"],
				"open":     nasdaqNullableNumber(row["open"]),
				"high":     nasdaqNullableNumber(row["high"]),
				"low":      nasdaqNullableNumber(row["low"]),
				"close":    nasdaqNullableNumber(row["close"]),
				"volume":   nasdaqNullableNumber(row["volume"]),
				"dividend": nasdaqNullableNumber(row["dividend"]),
				"split":    nasdaqNullableNumber(row["split"]),
			})
		}
		nextCursorId := result.(map[string]any)["nextCursorId"]
		return map[string]any{"quotes": quotes, "nextCursorId": nextCursorId}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func (e *nasdaqExecutor) queryDatatable(ctx context.Context, apiKey, code string, query url.Values) (any, error) {
	payload, err := e.get(ctx, apiKey, "/datatables/"+nasdaqPath(code)+".json", query)
	if err != nil {
		return nil, err
	}
	record, err := nasdaqObject(payload, "response")
	if err != nil {
		return nil, err
	}
	datatable, err := nasdaqObject(record["datatable"], "datatable")
	if err != nil {
		return nil, err
	}
	columns, err := nasdaqColumns(datatable["columns"])
	if err != nil {
		return nil, err
	}
	rawRows, ok := datatable["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Nasdaq response missing datatable.data array.")
	}
	rows := make([]map[string]any, 0, len(rawRows))
	for i, item := range rawRows {
		values, ok := item.([]any)
		if !ok || len(values) != len(columns) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Nasdaq datatable.data[%d] does not match columns.", i)
		}
		row := map[string]any{}
		for j, column := range columns {
			value := values[j]
			switch value.(type) {
			case string, float64, bool, nil:
				row[column["name"].(string)] = value
			default:
				return nil, contract.Errorf(contract.ErrProviderRequest, "Nasdaq datatable.data[%d][%d] must be a scalar.", i, j)
			}
		}
		rows = append(rows, row)
	}
	nextCursorID := any(nil)
	if meta, ok := record["meta"].(map[string]any); ok {
		nextCursorID = nasdaqNullableString(meta["next_cursor_id"])
	}
	return map[string]any{"columns": columns, "rows": rows, "nextCursorId": nextCursorID}, nil
}

func (e *nasdaqExecutor) get(ctx context.Context, apiKey, path string, query url.Values) (any, error) {
	params := url.Values{}
	for key, values := range query {
		params[key] = append([]string(nil), values...)
	}
	params.Set("api_key", apiKey)
	target := e.baseURL + path + "?" + params.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"x-api-token": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if quandlError, ok := record["quandl_error"].(map[string]any); ok {
			message, _ = quandlError["message"].(string)
		}
	}
	if status < 200 || status >= 300 || message != "" {
		if message == "" {
			message = "Nasdaq request failed with status " + strconv.Itoa(status)
		}
		mapped := status
		if strings.Contains(strings.ToLower(message), "speed limit") {
			mapped = http.StatusTooManyRequests
		}
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(mapped, providers.ProviderRedactKey(message, apiKey)), apiKey)
	}
	return payload, nil
}

func nasdaqDatatableCode(value any) (string, error) {
	code, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "datatableCode must use VENDOR/TABLE format.")
	}
	code = strings.TrimSpace(code)
	parts := strings.Split(code, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "datatableCode must use VENDOR/TABLE format.")
	}
	return code, nil
}

func nasdaqPath(code string) string {
	parts := strings.Split(code, "/")
	return url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1])
}

func nasdaqRowDatatableCode(input map[string]any) (string, error) {
	code := providers.ProviderOptionalString(input, "datatableCode")
	vendor := providers.ProviderOptionalString(input, "vendorCode")
	table := providers.ProviderOptionalString(input, "tableCode")
	if code != "" && vendor != "" && table != "" {
		parsed, err := nasdaqDatatableCode(code)
		if err != nil {
			return "", err
		}
		if parsed != vendor+"/"+table {
			return "", contract.Errorf(contract.ErrInvalidInput, "datatableCode and vendorCode + tableCode must identify the same datatable.")
		}
	}
	if code != "" {
		return nasdaqDatatableCode(code)
	}
	if vendor != "" && table != "" {
		return nasdaqDatatableCode(vendor + "/" + table)
	}
	if vendor != "" || table != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "vendorCode and tableCode must be provided together.")
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "datatableCode or vendorCode + tableCode is required.")
}

func nasdaqAddQueryOptions(query url.Values, input map[string]any, allowColumns bool) error {
	if allowColumns {
		switch value := input["columns"].(type) {
		case nil:
		case string:
			parts := nasdaqSplitColumns(value)
			if len(parts) > 0 {
				query.Set("qopts.columns", strings.Join(parts, ","))
			}
		case []any:
			parts := make([]string, 0, len(value))
			for _, item := range value {
				text, ok := item.(string)
				if !ok || strings.TrimSpace(text) == "" {
					return contract.Errorf(contract.ErrInvalidInput, "columns entries must be non-empty strings.")
				}
				parts = append(parts, strings.TrimSpace(text))
			}
			if len(parts) > 0 {
				query.Set("qopts.columns", strings.Join(parts, ","))
			}
		default:
			return contract.Errorf(contract.ErrInvalidInput, "columns must be a string or string array.")
		}
	}
	if n, ok, err := providers.ProviderOptionalInt(input, "perPage"); err != nil {
		return err
	} else if ok {
		if n < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "perPage must be a positive integer.")
		}
		query.Set("qopts.per_page", strconv.Itoa(n))
	}
	if value := providers.ProviderOptionalString(input, "cursorId"); value != "" {
		query.Set("qopts.cursor_id", value)
	}
	return nil
}

func nasdaqSplitColumns(value string) []string {
	parts := []string{}
	for _, part := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return parts
}

func nasdaqColumns(value any) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Nasdaq response missing datatable.columns array.")
	}
	columns := make([]map[string]any, 0, len(items))
	for i, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Nasdaq datatable.columns[%d] must be an object.", i)
		}
		columns = append(columns, map[string]any{"name": record["name"], "type": record["type"]})
	}
	return columns, nil
}

func nasdaqStringList(value any, label string) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Nasdaq response missing %s array.", label)
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Nasdaq %s entries must be strings.", label)
		}
		result = append(result, text)
	}
	return result, nil
}

func nasdaqObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Nasdaq response missing %s object.", label)
	}
	return record, nil
}

func nasdaqNullableString(value any) any {
	text, ok := value.(string)
	if !ok || text == "" {
		return nil
	}
	return text
}

func nasdaqNullableNumber(value any) any {
	number, ok := value.(float64)
	if !ok {
		return nil
	}
	return number
}
