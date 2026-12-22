package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	captainBiAPIBaseURL = "https://openapi.captainbi.com"
	captainBiTokenURL   = captainBiAPIBaseURL + "/oauth2/token"
	captainBiPage       = 1
	captainBiRows       = 100
)

var captainBiProxyPaths = map[string]bool{
	"/v1/open_user/get_channel_list":                         true,
	"/v1/open_goods/get_goods_list":                          true,
	"/v1/open_goods/get_goods_item_list":                     true,
	"/v1/open_fba/inventory_list":                            true,
	"/v1/open_goods/get_business_report":                     true,
	"/v1/open_channel_finance/get_analysis_by_order":         true,
	"/v1/open_channel_finance/get_analysis_by_finance":       true,
	"/v1/open_channel_finance/get_month_analysis_by_order":   true,
	"/v1/open_channel_finance/get_month_analysis_by_finance": true,
	"/v1/open_goods_finance/get_analysis_by_order":           true,
	"/v1/open_goods_finance/get_analysis_by_finance":         true,
	"/v1/open_goods_finance/get_month_analysis_by_order":     true,
	"/v1/open_goods_finance/get_month_analysis_by_finance":   true,
	"/v1/open_order/get_return_report":                       true,
	"/v1/open_order/get_refund_list":                         true,
}

type captainBiCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type captainBiPageResult struct {
	items   []any
	message any
	total   any
}

// captainBiExecutor implements the CaptainBI store, product, inventory,
// finance, return, and refund actions, the token identity query, and the proxy.
type captainBiExecutor struct {
	client *http.Client
	apiURL string
}

func NewCaptainBiExecutor() *captainBiExecutor {
	return &captainBiExecutor{client: http.DefaultClient, apiURL: captainBiAPIBaseURL}
}

func (e *captainBiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readCaptainBiCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if err := captainBiValidateInput(req.ActionID, req.Input); err != nil {
		return nil, err
	}
	token, err := e.accessToken(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	page, err := captainBiInteger(req.Input["page"], captainBiPage, "page")
	if err != nil {
		return nil, err
	}
	rows, err := captainBiInteger(req.Input["rows"], captainBiRows, "rows")
	if err != nil {
		return nil, err
	}

	path := ""
	operation := ""
	query := url.Values{}
	openChannelID := ""
	switch req.ActionID {
	case "captainbi.list_stores":
		path, operation = "/v1/open_user/get_channel_list", "list stores"
		captainBiSetQuery(query, "start_modified_time", req.Input["startModifiedTime"])
		captainBiSetQuery(query, "end_modified_time", req.Input["endModifiedTime"])
	case "captainbi.list_products", "captainbi.list_product_details":
		if req.ActionID == "captainbi.list_products" {
			path, operation = "/v1/open_goods/get_goods_list", "list products"
		} else {
			path, operation = "/v1/open_goods/get_goods_item_list", "list product details"
		}
		openChannelID, err = captainBiRequiredString(req.Input["openChannelId"], "openChannelId")
		if err != nil {
			return nil, err
		}
		captainBiSetQuery(query, "start_modified_time", req.Input["startModifiedTime"])
		captainBiSetQuery(query, "end_modified_time", req.Input["endModifiedTime"])
	case "captainbi.list_inventory":
		path, operation = "/v1/open_fba/inventory_list", "list inventory"
		openChannelID, err = captainBiRequiredString(req.Input["openChannelId"], "openChannelId")
		if err != nil {
			return nil, err
		}
		captainBiSetQuery(query, "start_modified_time", req.Input["startModifiedTime"])
		captainBiSetQuery(query, "end_modified_time", req.Input["endModifiedTime"])
		captainBiSetQuery(query, "sku", req.Input["sku"])
		captainBiSetQuery(query, "asin", req.Input["asin"])
	case "captainbi.get_business_report":
		path, operation = "/v1/open_goods/get_business_report", "get business report"
		openChannelID, err = captainBiRequiredString(req.Input["openChannelId"], "openChannelId")
		if err != nil {
			return nil, err
		}
		captainBiSetQuery(query, "start_create_time", req.Input["startCreateTime"])
		captainBiSetQuery(query, "end_create_time", req.Input["endCreateTime"])
	case "captainbi.get_store_profit_report", "captainbi.get_product_profit_report":
		period, err := captainBiRequiredEnum(req.Input["period"], "period", []string{"day", "month"})
		if err != nil {
			return nil, err
		}
		accountingBasis, err := captainBiRequiredEnum(req.Input["accountingBasis"], "accountingBasis", []string{"order", "finance"})
		if err != nil {
			return nil, err
		}
		reportDate, err := captainBiRequiredString(req.Input["reportDate"], "reportDate")
		if err != nil {
			return nil, err
		}
		dimension := "channel"
		operation = "get store profit report"
		if req.ActionID == "captainbi.get_product_profit_report" {
			dimension = "goods"
			operation = "get product profit report"
		}
		endpoint := "get_analysis"
		if period == "month" {
			endpoint = "get_month_analysis"
		}
		path = "/v1/open_" + dimension + "_finance/" + endpoint + "_by_" + accountingBasis
		openChannelID, err = captainBiRequiredString(req.Input["openChannelId"], "openChannelId")
		if err != nil {
			return nil, err
		}
		query.Set("report_date", reportDate)
	case "captainbi.list_returns":
		path, operation = "/v1/open_order/get_return_report", "list returns"
		openChannelID, err = captainBiRequiredString(req.Input["openChannelId"], "openChannelId")
		if err != nil {
			return nil, err
		}
		captainBiSetQuery(query, "start_modified_time", req.Input["startModifiedTime"])
		captainBiSetQuery(query, "end_modified_time", req.Input["endModifiedTime"])
		captainBiSetQuery(query, "report_date", req.Input["reportDate"])
	case "captainbi.list_refunds":
		path, operation = "/v1/open_order/get_refund_list", "list refunds"
		openChannelID, err = captainBiRequiredString(req.Input["openChannelId"], "openChannelId")
		if err != nil {
			return nil, err
		}
		captainBiSetQuery(query, "start_modified_time", req.Input["startModifiedTime"])
		captainBiSetQuery(query, "end_modified_time", req.Input["endModifiedTime"])
		captainBiSetQuery(query, "report_date", req.Input["reportDate"])
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	response, err := e.requestPage(ctx, token, path, operation, page, rows, openChannelID, query)
	if err != nil {
		return nil, err
	}

	key := ""
	normalize := captainBiIdentity
	switch req.ActionID {
	case "captainbi.list_stores":
		key, normalize = "stores", captainBiStore
	case "captainbi.list_products":
		key, normalize = "products", captainBiProduct
	case "captainbi.list_product_details":
		key, normalize = "productDetails", captainBiProductDetail
	case "captainbi.list_inventory":
		key, normalize = "inventory", captainBiInventory
	case "captainbi.get_business_report":
		key, normalize = "metrics", captainBiBusinessMetric
	case "captainbi.get_store_profit_report", "captainbi.get_product_profit_report":
		key, normalize = "profits", captainBiProfit
	case "captainbi.list_returns":
		key, normalize = "returns", captainBiReturn
	case "captainbi.list_refunds":
		key, normalize = "refunds", captainBiRefund
	}
	items := make([]any, 0, len(response.items))
	for _, item := range response.items {
		items = append(items, normalize(item))
	}
	hasMore := any(nil)
	if total, ok := response.total.(int64); ok {
		hasMore = int64(page*rows) < total
	}

	return map[string]any{
		key:        items,
		"page":     page,
		"pageSize": rows,
		"total":    response.total,
		"hasMore":  hasMore,
		"message":  response.message,
	}, nil
}

// QueryIdentity exchanges the app credentials; CaptainBI exposes no account id.
func (e *captainBiExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readCaptainBiCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.accessToken(ctx, parsed, true); err != nil {
		return "", err
	}

	return "", nil
}

func readCaptainBiCredential(credentials string) (captainBiCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return captainBiCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The CaptainBI Connection credential is required.")
	}
	var credential captainBiCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return captainBiCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The CaptainBI Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	if credential.ClientID == "" {
		return captainBiCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "clientId is required")
	}
	if credential.ClientSecret == "" {
		return captainBiCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "clientSecret is required")
	}

	return credential, nil
}

func (e *captainBiExecutor) accessToken(ctx context.Context, credential captainBiCredential, validate bool) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.apiURL + "/oauth2/token",
		Multipart: &providers.MultipartBody{Parts: []providers.MultipartPart{
			{Name: "grant_type", Content: []byte("client_credentials")},
			{Name: "client_id", Content: []byte(credential.ClientID)},
			{Name: "client_secret", Content: []byte(credential.ClientSecret)},
			{Name: "scope", Content: []byte("all")},
		}},
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return "", err
	}
	payload, parseErr := captainBiPayload(raw, status)
	if status < 200 || status >= 300 {
		return "", captainBiHTTPError(status, payload, validate, "access token exchange")
	}
	if parseErr != nil {
		return "", parseErr
	}
	record, _ := payload.(map[string]any)
	if code, ok := captainBiReadInteger(record, "code"); ok && code != 200 {
		return "", captainBiBusinessError(code, record, validate, "access token exchange")
	}
	token, _ := captainBiReadString(record, "access_token")
	token = strings.TrimSpace(token)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "CaptainBI access token is missing")
	}

	return token, nil
}

func (e *captainBiExecutor) requestPage(ctx context.Context, token, path, operation string, page, rows int, openChannelID string, query url.Values) (captainBiPageResult, error) {
	target, err := url.Parse(e.apiURL + path)
	if err != nil {
		return captainBiPageResult{}, contract.Errorf(contract.ErrProviderRequest, "CaptainBI API URL is invalid")
	}
	values := target.Query()
	values.Set("page", strconv.Itoa(page))
	values.Set("rows", strconv.Itoa(rows))
	for key, list := range query {
		for _, value := range list {
			values.Set(key, value)
		}
	}
	target.RawQuery = values.Encode()
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + token,
	}
	if openChannelID != "" {
		headers["OpenChannelId"] = openChannelID
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target.String(), Headers: headers})
	if err != nil {
		return captainBiPageResult{}, err
	}
	payload, parseErr := captainBiPayload(raw, status)
	if status < 200 || status >= 300 {
		return captainBiPageResult{}, captainBiHTTPError(status, payload, false, operation)
	}
	if parseErr != nil {
		return captainBiPageResult{}, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return captainBiPageResult{}, contract.Errorf(contract.ErrProviderRequest, "CaptainBI %s returned an invalid response", operation)
	}
	code, ok := captainBiReadInteger(record, "code")
	if !ok || code != 200 {
		return captainBiPageResult{}, captainBiBusinessError(code, record, false, operation)
	}
	items, ok := record["data"].([]any)
	if !ok {
		return captainBiPageResult{}, contract.Errorf(contract.ErrProviderRequest, "CaptainBI %s response is missing data", operation)
	}
	total := any(nil)
	if value, ok := captainBiReadInteger(record, "max_result"); ok && value >= 0 {
		total = int64(value)
	}
	message := any(nil)
	if text, ok := captainBiReadString(record, "msg", "message"); ok {
		message = text
	}

	return captainBiPageResult{items: items, message: message, total: total}, nil
}

// captainBiPayload keeps non-JSON error bodies as text and rejects malformed JSON on success.
func captainBiPayload(raw []byte, status int) (any, error) {
	text := string(raw)
	if text == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CaptainBI returned malformed JSON")
		}
		return text, nil
	}

	return payload, nil
}

func captainBiHTTPError(status int, payload any, validate bool, operation string) error {
	message := captainBiErrorMessage(payload)
	if message == "" {
		message = "CaptainBI " + operation + " failed with status " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if validate && (status == 400 || status == 401 || status == 403) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status == http.StatusUnauthorized || (operation == "access token exchange" && (status == 400 || status == 403)) {
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	}
	if status == http.StatusForbidden {
		return providers.ProviderStatusError(http.StatusForbidden, message)
	}
	if status == 400 || status == 404 || status == 409 || status == 422 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func captainBiBusinessError(code int, payload map[string]any, validate bool, operation string) error {
	message, _ := captainBiReadString(payload, "msg", "message", "error")
	if message == "" {
		message = "CaptainBI " + operation + " failed"
		if code != 0 {
			message += " with code " + strconv.Itoa(code)
		}
	}
	switch code {
	case 100903:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case 100904, 100910:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case 100902, 100906, 100907:
		if validate {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case 100901, 100905, 100908, 100909, 100911, 100912, 100913, 100914:
		return providers.ProviderStatusError(http.StatusForbidden, message)
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
}

func captainBiErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	text, _ := captainBiReadString(record, "msg", "message", "error_description", "error", "code")

	return text
}

func captainBiValidateInput(actionID string, input map[string]any) error {
	if actionID == "captainbi.get_store_profit_report" || actionID == "captainbi.get_product_profit_report" {
		period, err := captainBiRequiredEnum(input["period"], "period", []string{"day", "month"})
		if err != nil {
			return err
		}
		reportDate, err := captainBiRequiredString(input["reportDate"], "reportDate")
		if err != nil {
			return err
		}
		expected := 8
		if period == "month" {
			expected = 6
		}
		if len(reportDate) != expected {
			if period == "month" {
				return contract.Errorf(contract.ErrInvalidInput, "reportDate must use YYYYMM format")
			}
			return contract.Errorf(contract.ErrInvalidInput, "reportDate must use YYYYMMDD format")
		}
		return nil
	}
	created := actionID == "captainbi.get_business_report"
	startField, endField := "startModifiedTime", "endModifiedTime"
	if created {
		startField, endField = "startCreateTime", "endCreateTime"
	}

	return captainBiValidateTimestampRange(input, startField, endField)
}

func captainBiValidateTimestampRange(input map[string]any, startField, endField string) error {
	start, startOK := input[startField]
	end, endOK := input[endField]
	if startOK != endOK {
		return contract.Errorf(contract.ErrInvalidInput, "%s and %s must be provided together", startField, endField)
	}
	startNumber, startIsNumber := start.(float64)
	endNumber, endIsNumber := end.(float64)
	if !startIsNumber || !endIsNumber {
		return nil
	}
	milliseconds := startNumber > 10_000_000_000
	if milliseconds != (endNumber > 10_000_000_000) {
		return contract.Errorf(contract.ErrInvalidInput, "%s and %s must use the same timestamp unit", startField, endField)
	}
	if startNumber > endNumber {
		return contract.Errorf(contract.ErrInvalidInput, "%s must not be later than %s", startField, endField)
	}
	span := endNumber - startNumber
	limit := float64(2_678_400)
	if milliseconds {
		limit = 2_678_400_000
	}
	if span > limit {
		return contract.Errorf(contract.ErrInvalidInput, "CaptainBI timestamp ranges cannot exceed 31 days")
	}

	return nil
}

func captainBiRequiredString(value any, field string) (string, error) {
	text, _ := value.(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}

	return text, nil
}

func captainBiRequiredEnum(value any, field string, allowed []string) (string, error) {
	text, ok := value.(string)
	if ok {
		for _, candidate := range allowed {
			if text == candidate {
				return text, nil
			}
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s is invalid", field)
}

func captainBiInteger(value any, fallback int, field string) (int, error) {
	if value == nil {
		return fallback, nil
	}
	number, ok := value.(float64)
	if !ok || number != float64(int64(number)) {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer", field)
	}

	return int(number), nil
}

func captainBiSetQuery(query url.Values, key string, value any) {
	if value == nil {
		return
	}
	if text, ok := value.(string); ok && text == "" {
		return
	}
	switch typed := value.(type) {
	case string:
		query.Set(key, typed)
	case float64:
		query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
	case bool:
		query.Set(key, strconv.FormatBool(typed))
	}
}

func captainBiReadString(input map[string]any, keys ...string) (string, bool) {
	for _, key := range keys {
		switch value := input[key].(type) {
		case string:
			return value, true
		case float64:
			return strconv.FormatFloat(value, 'f', -1, 64), true
		case bool:
			return strconv.FormatBool(value), true
		}
	}

	return "", false
}

func captainBiReadNumber(input map[string]any, keys ...string) (float64, bool) {
	for _, key := range keys {
		switch value := input[key].(type) {
		case float64:
			return value, true
		case string:
			if strings.TrimSpace(value) == "" {
				continue
			}
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				return parsed, true
			}
		}
	}

	return 0, false
}

func captainBiReadInteger(input map[string]any, keys ...string) (int, bool) {
	number, ok := captainBiReadNumber(input, keys...)
	if !ok || number != float64(int(number)) {
		return 0, false
	}

	return int(number), true
}

func captainBiIdentity(value any) map[string]any {
	record, _ := value.(map[string]any)

	return record
}

func captainBiRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		return map[string]any{}
	}

	return record
}

func captainBiCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func captainBiOptionalInteger(record map[string]any, key string) any {
	if value, ok := captainBiReadInteger(record, key); ok {
		return int64(value)
	}

	return nil
}

func captainBiOptionalNumber(record map[string]any, key string) any {
	if value, ok := captainBiReadNumber(record, key); ok {
		return value
	}

	return nil
}

func captainBiOptionalString(record map[string]any, key string) any {
	if value, ok := captainBiReadString(record, key); ok {
		return value
	}

	return nil
}

func captainBiStore(value any) map[string]any {
	item := captainBiRecord(value)

	return captainBiCompact(map[string]any{
		"id":            captainBiOptionalInteger(item, "id"),
		"siteId":        captainBiOptionalInteger(item, "site_id"),
		"name":          captainBiOptionalString(item, "title"),
		"merchantId":    captainBiOptionalString(item, "Merchant_ID"),
		"openChannelId": captainBiOptionalString(item, "open_channel_id"),
		"status":        captainBiOptionalInteger(item, "status"),
		"operationMode": captainBiOptionalInteger(item, "goods_operation_pattern"),
		"createdAt":     captainBiOptionalInteger(item, "create_time"),
		"modifiedAt":    captainBiOptionalInteger(item, "modified_time"),
	})
}

func captainBiProduct(value any) map[string]any {
	item := captainBiRecord(value)
	deleted := captainBiOptionalInteger(item, "is_delete")
	deletedFlag := any(nil)
	if number, ok := deleted.(int64); ok {
		deletedFlag = number == 1
	}

	return captainBiCompact(map[string]any{
		"id":            captainBiOptionalInteger(item, "id"),
		"siteId":        captainBiOptionalInteger(item, "site_id"),
		"sku":           captainBiOptionalString(item, "sku"),
		"asin":          captainBiOptionalString(item, "asin"),
		"parentAsin":    captainBiOptionalString(item, "parent_asin"),
		"transportMode": captainBiOptionalInteger(item, "Transport_mode"),
		"title":         captainBiOptionalString(item, "title"),
		"description":   captainBiOptionalString(item, "description"),
		"imageUrl":      captainBiOptionalString(item, "image"),
		"price":         captainBiOptionalNumber(item, "price"),
		"status":        captainBiOptionalInteger(item, "status"),
		"listingStatus": captainBiOptionalInteger(item, "up_status"),
		"deleted":       deletedFlag,
		"createdAt":     captainBiOptionalInteger(item, "create_time"),
		"modifiedAt":    captainBiOptionalInteger(item, "modified_time"),
	})
}

func captainBiProductDetail(value any) map[string]any {
	item := captainBiRecord(value)

	return captainBiCompact(map[string]any{
		"productId":            captainBiOptionalInteger(item, "amazon_goods_id"),
		"fnsku":                captainBiOptionalString(item, "fnsku"),
		"purchaseCostCurrency": captainBiOptionalString(item, "purchasing_cost_currency_code"),
		"purchaseCost":         captainBiOptionalNumber(item, "purchasing_cost"),
		"purchaseCostCny":      captainBiOptionalNumber(item, "purchasing_cny_cost"),
		"fbaCostCurrency":      captainBiOptionalString(item, "fba_cost_currency_code"),
		"fbaCost":              captainBiOptionalNumber(item, "fba_cost"),
		"fbaCostCny":           captainBiOptionalNumber(item, "fba_cny_cost"),
		"fbmCostCurrency":      captainBiOptionalString(item, "fbm_cost_currency_code"),
		"fbmCost":              captainBiOptionalNumber(item, "fbm_cost"),
		"fbmCostCny":           captainBiOptionalNumber(item, "fbm_cny_cost"),
		"price":                captainBiOptionalNumber(item, "your_price"),
		"salePrice":            captainBiOptionalNumber(item, "sales_price"),
		"groupId":              captainBiOptionalInteger(item, "group_id"),
		"operatorId":           captainBiOptionalInteger(item, "operation_user_admin_id"),
		"tagIds":               captainBiOptionalString(item, "tags_id"),
		"createdAt":            captainBiOptionalInteger(item, "create_time"),
		"modifiedAt":           captainBiOptionalInteger(item, "modified_time"),
	})
}

func captainBiInventory(value any) map[string]any {
	item := captainBiRecord(value)

	return captainBiCompact(map[string]any{
		"id":                         captainBiOptionalInteger(item, "id"),
		"title":                      captainBiOptionalString(item, "title"),
		"asin":                       captainBiOptionalString(item, "asin"),
		"sku":                        captainBiOptionalString(item, "SKU"),
		"fulfillableQuantity":        captainBiOptionalInteger(item, "fulfillable_quantity"),
		"inboundShippedQuantity":     captainBiOptionalInteger(item, "inbound_shipped_quantity"),
		"inboundReceivingQuantity":   captainBiOptionalInteger(item, "inbound_receiving_quantity"),
		"inboundWorkingQuantity":     captainBiOptionalInteger(item, "inbound_working_quantity"),
		"reservedQuantity":           captainBiOptionalInteger(item, "reserved_quantity"),
		"unsellableQuantity":         captainBiOptionalInteger(item, "unsellable_quantity"),
		"sales1Day":                  captainBiOptionalInteger(item, "_1_day_sale"),
		"sales7Days":                 captainBiOptionalInteger(item, "_7_day_sale"),
		"sales30Days":                captainBiOptionalInteger(item, "_30_day_sale"),
		"averageDailySales":          captainBiOptionalInteger(item, "day_sale"),
		"availableDays":              captainBiOptionalString(item, "available_days"),
		"replenishmentQuantity":      captainBiOptionalString(item, "replenishment_quantity"),
		"suggestedReplenishmentTime": captainBiOptionalString(item, "suggested_replenishment_time"),
	})
}

func captainBiBusinessMetric(value any) map[string]any {
	item := captainBiRecord(value)

	return captainBiCompact(map[string]any{
		"id":                   captainBiOptionalInteger(item, "id"),
		"parentAsin":           captainBiOptionalString(item, "parent_asin"),
		"asin":                 captainBiOptionalString(item, "asin"),
		"sku":                  captainBiOptionalString(item, "sku"),
		"title":                captainBiOptionalString(item, "title"),
		"visits":               captainBiOptionalString(item, "number_of_visits"),
		"buyerVisitPercentage": captainBiOptionalNumber(item, "percentage_of_buyer_visits"),
		"browsePercentage":     captainBiOptionalNumber(item, "browse_percentage"),
		"buyBoxWinRate":        captainBiOptionalString(item, "buy_button_winning_rate"),
		"unitsOrdered":         captainBiOptionalNumber(item, "types_of_goods_ordered"),
		"b2bUnitsOrdered":      captainBiOptionalNumber(item, "types_of_goods_ordered_by_b2b"),
		"conversionRate":       captainBiOptionalNumber(item, "order_conversion_rate"),
		"b2bConversionRate":    captainBiOptionalNumber(item, "order_conversion_rate_by_b2b"),
		"sales":                captainBiOptionalNumber(item, "sales_of_ordered_goods"),
		"b2bSales":             captainBiOptionalNumber(item, "sales_of_ordered_goods_by_b2b"),
	})
}

func captainBiProfit(value any) map[string]any {
	item := captainBiRecord(value)

	return captainBiCompact(map[string]any{
		"sku":              captainBiOptionalString(item, "sku"),
		"channelId":        captainBiOptionalInteger(item, "channel_id"),
		"siteId":           captainBiOptionalInteger(item, "site_id"),
		"reportTime":       captainBiOptionalString(item, "time"),
		"totalIncome":      captainBiOptionalNumber(item, "cost_profit_total_income"),
		"totalExpenses":    captainBiOptionalNumber(item, "cost_profit_total_pay"),
		"profit":           captainBiOptionalNumber(item, "cost_profit_profit"),
		"profitRate":       captainBiOptionalNumber(item, "cost_profit_profit_rate"),
		"sales":            captainBiOptionalNumber(item, "sale_sales_quota"),
		"refundAmount":     captainBiOptionalNumber(item, "sales_refund"),
		"unitsSold":        captainBiOptionalNumber(item, "sale_sales_volume"),
		"unitsReturned":    captainBiOptionalNumber(item, "sale_return_goods_number"),
		"advertisingCost":  captainBiOptionalNumber(item, "cpc_cost"),
		"productCost":      captainBiOptionalNumber(item, "purchase_logistics_purchase_cost"),
		"logisticsCost":    captainBiOptionalNumber(item, "purchase_logistics_logistics_cost"),
		"platformExpenses": captainBiOptionalNumber(item, "platform_expenses"),
	})
}

func captainBiReturn(value any) map[string]any {
	item := captainBiRecord(value)

	return captainBiCompact(map[string]any{
		"id":                  captainBiOptionalInteger(item, "id"),
		"orderId":             captainBiOptionalString(item, "order_id"),
		"channelId":           captainBiOptionalInteger(item, "channel_id"),
		"asin":                captainBiOptionalString(item, "asin"),
		"sku":                 captainBiOptionalString(item, "sku"),
		"orderTime":           captainBiOptionalInteger(item, "order_time"),
		"returnDate":          captainBiOptionalInteger(item, "return_data"),
		"quantity":            captainBiOptionalInteger(item, "return_nums"),
		"reason":              captainBiOptionalString(item, "return_reason"),
		"status":              captainBiOptionalString(item, "status"),
		"fulfillmentCenterId": captainBiOptionalString(item, "fulfillment_center_id"),
		"disposition":         captainBiOptionalString(item, "detailed_disposition"),
	})
}

func captainBiRefund(value any) map[string]any {
	item := captainBiRecord(value)

	return captainBiCompact(map[string]any{
		"id":                    captainBiOptionalInteger(item, "id"),
		"orderId":               captainBiOptionalString(item, "order_id"),
		"channelId":             captainBiOptionalInteger(item, "channel_id"),
		"asin":                  captainBiOptionalString(item, "asin"),
		"sku":                   captainBiOptionalString(item, "sku"),
		"orderTime":             captainBiOptionalInteger(item, "order_time"),
		"refundTime":            captainBiOptionalInteger(item, "refund_time"),
		"returnedDate":          captainBiOptionalInteger(item, "returned_date"),
		"quantity":              captainBiOptionalInteger(item, "quantity"),
		"refundAmount":          captainBiOptionalNumber(item, "refund"),
		"returnCommission":      captainBiOptionalNumber(item, "return_and_return_commission"),
		"distributionFee":       captainBiOptionalNumber(item, "distribution_fee"),
		"fbaRefundTreatmentFee": captainBiOptionalNumber(item, "fba_refund_treatment_fee"),
		"fbaRefundFee":          captainBiOptionalNumber(item, "fba_refund_fee"),
		"refundManagementFee":   captainBiOptionalNumber(item, "refund_management_fee"),
		"reason":                captainBiOptionalString(item, "reason"),
		"disposition":           captainBiOptionalString(item, "disposition"),
		"status":                captainBiOptionalString(item, "status"),
	})
}

// captainBiProxy forwards curated GET requests to CaptainBI with a bearer token.
type captainBiProxy struct {
	executor *captainBiExecutor
}

func NewCaptainBiProxy() *captainBiProxy {
	return &captainBiProxy{executor: NewCaptainBiExecutor()}
}

func (p *captainBiProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	if strings.ToUpper(req.Method) != http.MethodGet {
		return nil, contract.Errorf(contract.ErrInvalidInput, "captainbi proxy only supports GET")
	}
	path := req.Path
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if !captainBiProxyPaths[path] {
		return nil, contract.Errorf(contract.ErrInvalidInput, "captainbi proxy only supports curated read endpoints")
	}
	credential, err := readCaptainBiCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := p.executor.accessToken(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return map[string]string{"authorization": "Bearer " + token}
		},
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": token})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The CaptainBI Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return forward.Proxy(ctx, req)
}
