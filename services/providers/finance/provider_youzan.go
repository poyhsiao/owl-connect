package finance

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

const youzanAPIBaseURL = "https://open.youzanyun.com"

type youzanCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	GrantID      string `json:"grantId"`
}

type youzanToken struct {
	AccessToken string
	Scope       []any
	AuthorityID string
}

// youzanExecutor implements the Youzan shop, item, order, refund, and
// logistics actions, the token identity query, and the Youzan proxy.
type youzanExecutor struct {
	client *http.Client
	apiURL string
}

func NewYouzanExecutor() *youzanExecutor {
	return &youzanExecutor{client: http.DefaultClient, apiURL: youzanAPIBaseURL}
}

func (e *youzanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readYouzanCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "youzan.get_shop":
		data, err := e.requestAPI(ctx, credential, "youzan.shop.basic.get", "3.0.0", map[string]any{})
		if err != nil {
			return nil, err
		}
		shop, err := youzanObject(data, "Youzan shop")
		return map[string]any{"shop": shop}, err
	case "youzan.list_inventory_items":
		page, pageSize, err := youzanPageWindow(req.Input, 40, 4000)
		if err != nil {
			return nil, err
		}
		body, err := youzanCompactBody(map[string]any{
			"banner":            youzanOptionalString(req.Input["status"]),
			"q":                 youzanOptionalString(req.Input["query"]),
			"order_by":          youzanOptionalString(req.Input["orderBy"]),
			"update_time_start": req.Input["updatedAfter"],
			"update_time_end":   req.Input["updatedBefore"],
			"node_kdt_id":       req.Input["nodeKdtId"],
			"page_no":           page,
			"page_size":         pageSize,
		})
		if err != nil {
			return nil, err
		}
		data, err := e.requestAPI(ctx, credential, "youzan.items.inventory.get", "3.0.0", body)
		if err != nil {
			return nil, err
		}
		record, err := youzanObject(data, "Youzan inventory")
		if err != nil {
			return nil, err
		}
		items, err := youzanObjectArray(record["items"], "Youzan inventory items")
		if err != nil {
			return nil, err
		}
		total, err := youzanNonNegativeInteger(record["count"], "Youzan inventory total")
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize}, nil
	case "youzan.get_item":
		body, err := youzanCompactBody(map[string]any{"item_id": req.Input["itemId"]})
		if err != nil {
			return nil, err
		}
		data, err := e.requestAPI(ctx, credential, "youzan.item.detail.get", "1.0.1", body)
		if err != nil {
			return nil, err
		}
		item, err := youzanObject(data, "Youzan item")
		return map[string]any{"item": item}, err
	case "youzan.list_onsale_items":
		page, pageSize, err := youzanPageWindow(req.Input, 20, 5000)
		if err != nil {
			return nil, err
		}
		kdtID := any(nil)
		if req.Input["kdtId"] != nil {
			kdtID = req.Input["kdtId"]
		} else if parsed, err := strconv.ParseFloat(credential.GrantID, 64); err == nil {
			kdtID = parsed
		}
		channel := any(float64(0))
		if req.Input["channel"] != nil {
			channel = req.Input["channel"]
		}
		var rangeQuery any
		if req.Input["updatedAfter"] != nil || req.Input["updatedBefore"] != nil {
			rangeQuery, err = youzanCompactBody(map[string]any{
				"min_update_time": req.Input["updatedAfter"],
				"max_update_time": req.Input["updatedBefore"],
			})
			if err != nil {
				return nil, err
			}
		}
		body, err := youzanCompactBody(map[string]any{
			"kdt_id":           kdtID,
			"channel":          channel,
			"is_displays":      []any{float64(1)},
			"sold_status_list": []any{float64(0), float64(1), float64(3)},
			"title":            youzanOptionalString(req.Input["title"]),
			"item_ids":         req.Input["itemIds"],
			"item_codes":       req.Input["itemCodes"],
			"item_range_query": rangeQuery,
			"page_no":          page,
			"page_size":        pageSize,
		})
		if err != nil {
			return nil, err
		}
		data, err := e.requestAPI(ctx, credential, "youzan.item.base.search", "1.0.0", body)
		if err != nil {
			return nil, err
		}
		record, err := youzanObject(data, "Youzan on-sale items")
		if err != nil {
			return nil, err
		}
		paginator, err := youzanObject(record["paginator"], "Youzan on-sale item paginator")
		if err != nil {
			return nil, err
		}
		items, err := youzanObjectArray(record["items"], "Youzan on-sale items")
		if err != nil {
			return nil, err
		}
		total, err := youzanNonNegativeInteger(paginator["total_count"], "Youzan on-sale item total")
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize}, nil
	case "youzan.list_orders":
		if err := youzanOrderTimePairs(req.Input); err != nil {
			return nil, err
		}
		page, pageSize, err := youzanPageWindow(req.Input, 20, 0)
		if err != nil {
			return nil, err
		}
		body, err := youzanCompactBody(map[string]any{
			"status":        youzanOptionalString(req.Input["status"]),
			"tid":           youzanOptionalString(req.Input["orderId"]),
			"keywords":      youzanOptionalString(req.Input["keywords"]),
			"goods_id":      req.Input["itemId"],
			"express_type":  youzanOptionalString(req.Input["expressType"]),
			"start_created": youzanOptionalString(req.Input["createdAfter"]),
			"end_created":   youzanOptionalString(req.Input["createdBefore"]),
			"start_update":  youzanOptionalString(req.Input["updatedAfter"]),
			"end_update":    youzanOptionalString(req.Input["updatedBefore"]),
			"start_success": youzanOptionalString(req.Input["completedAfter"]),
			"end_success":   youzanOptionalString(req.Input["completedBefore"]),
			"node_kdt_id":   req.Input["nodeKdtId"],
			"page_no":       page,
			"page_size":     pageSize,
		})
		if err != nil {
			return nil, err
		}
		data, err := e.requestAPI(ctx, credential, "youzan.trades.sold.get", "4.0.4", body)
		if err != nil {
			return nil, err
		}
		record, err := youzanObject(data, "Youzan orders")
		if err != nil {
			return nil, err
		}
		rawOrders, err := youzanObjectArray(record["full_order_info_list"], "Youzan orders")
		if err != nil {
			return nil, err
		}
		orders := make([]any, 0, len(rawOrders))
		for _, raw := range rawOrders {
			item, _ := raw.(map[string]any)
			order, err := youzanObject(item["full_order_info"], "Youzan order")
			if err != nil {
				return nil, err
			}
			orders = append(orders, order)
		}
		total, err := youzanNonNegativeInteger(record["total_results"], "Youzan order total")
		if err != nil {
			return nil, err
		}
		return map[string]any{"orders": orders, "total": total, "page": page, "pageSize": pageSize}, nil
	case "youzan.get_order":
		body, err := youzanCompactBody(map[string]any{"tid": youzanOptionalString(req.Input["orderId"])})
		if err != nil {
			return nil, err
		}
		data, err := e.requestAPI(ctx, credential, "youzan.trade.get", "4.0.2", body)
		if err != nil {
			return nil, err
		}
		record, err := youzanObject(data, "Youzan order")
		if err != nil {
			return nil, err
		}
		order, err := youzanObject(record["full_order_info"], "Youzan order detail")
		return map[string]any{"order": order}, err
	case "youzan.list_refunds":
		page, pageSize, err := youzanPageWindow(req.Input, 20, 3000)
		if err != nil {
			return nil, err
		}
		body, err := youzanCompactBody(map[string]any{
			"tid":               youzanOptionalString(req.Input["orderId"]),
			"refund_id":         youzanOptionalString(req.Input["refundId"]),
			"status":            youzanOptionalString(req.Input["status"]),
			"demand":            req.Input["demand"],
			"create_time_start": req.Input["createdAfter"],
			"create_time_end":   req.Input["createdBefore"],
			"update_time_start": req.Input["updatedAfter"],
			"update_time_end":   req.Input["updatedBefore"],
			"node_kdt_id":       req.Input["nodeKdtId"],
			"page_no":           page,
			"page_size":         pageSize,
		})
		if err != nil {
			return nil, err
		}
		data, err := e.requestAPI(ctx, credential, "youzan.trade.refund.search", "3.0.1", body)
		if err != nil {
			return nil, err
		}
		record, err := youzanObject(data, "Youzan refunds")
		if err != nil {
			return nil, err
		}
		refunds, err := youzanObjectArray(record["refunds"], "Youzan refunds")
		if err != nil {
			return nil, err
		}
		total, err := youzanNonNegativeInteger(record["total"], "Youzan refund total")
		if err != nil {
			return nil, err
		}
		return map[string]any{"refunds": refunds, "total": total, "page": page, "pageSize": pageSize}, nil
	case "youzan.get_refund":
		var queryOption any
		if include, ok := req.Input["includeAllConsultMessages"].(bool); ok {
			queryOption = map[string]any{"include_all_consult_message": include}
		}
		body, err := youzanCompactBody(map[string]any{
			"refund_id":    youzanOptionalString(req.Input["refundId"]),
			"query_option": queryOption,
		})
		if err != nil {
			return nil, err
		}
		data, err := e.requestAPI(ctx, credential, "youzan.trade.refund.get", "3.0.1", body)
		if err != nil {
			return nil, err
		}
		refund, err := youzanObject(data, "Youzan refund")
		return map[string]any{"refund": refund}, err
	case "youzan.get_order_logistics":
		sourceID := any(float64(1002))
		if req.Input["sourceId"] != nil {
			sourceID = req.Input["sourceId"]
		}
		data, err := e.requestAPI(ctx, credential, "youzan.logistics.order.batch.query", "1.0.0", map[string]any{
			"order_detail_params": []any{map[string]any{
				"order_id":  youzanOptionalString(req.Input["orderId"]),
				"source_id": sourceID,
			}},
		})
		if err != nil {
			return nil, err
		}
		packages, err := youzanObjectArray(data, "Youzan logistics packages")
		return map[string]any{"packages": packages}, err
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity exchanges the app credentials and reports the store authority id.
func (e *youzanExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readYouzanCredential(credential)
	if err != nil {
		return "", err
	}
	token, err := e.token(ctx, parsed, true)
	if err != nil {
		return "", err
	}

	return token.AuthorityID, nil
}

func readYouzanCredential(credentials string) (youzanCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return youzanCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Youzan Connection credential is required.")
	}
	var credential youzanCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return youzanCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Youzan Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	credential.GrantID = strings.TrimSpace(credential.GrantID)
	if credential.ClientID == "" || credential.ClientSecret == "" || credential.GrantID == "" {
		return youzanCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "youzan clientId, clientSecret, and grantId are required")
	}
	for _, character := range credential.GrantID {
		if character < '0' || character > '9' {
			return youzanCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "youzan grantId must contain only digits")
		}
	}

	return credential, nil
}

func (e *youzanExecutor) token(ctx context.Context, credential youzanCredential, validate bool) (youzanToken, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.apiURL + "/auth/token",
		Body: map[string]any{
			"authorize_type": "silent",
			"client_id":      credential.ClientID,
			"client_secret":  credential.ClientSecret,
			"grant_id":       credential.GrantID,
			"refresh":        false,
		},
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return youzanToken{}, err
	}
	payload, err := youzanPayload(raw)
	if err != nil {
		return youzanToken{}, err
	}
	data, _ := payload["data"].(map[string]any)
	accessToken, _ := data["access_token"].(string)
	code := payload["code"]
	codeOK := code == nil || code == float64(200)
	if status < 200 || status >= 300 || payload["success"] == false || !codeOK || accessToken == "" {
		return youzanToken{}, youzanTokenError(status, payload, validate)
	}
	scope := []any{}
	if text, ok := data["scope"].(string); ok {
		for _, part := range strings.Split(text, " ") {
			if part != "" {
				scope = append(scope, part)
			}
		}
	}
	authorityID, _ := data["authority_id"].(string)
	if authorityID == "" {
		authorityID = credential.GrantID
	}

	return youzanToken{AccessToken: accessToken, Scope: scope, AuthorityID: authorityID}, nil
}

func (e *youzanExecutor) requestAPI(ctx context.Context, credential youzanCredential, api, version string, body map[string]any) (any, error) {
	token, err := e.token(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	target := e.apiURL + "/api/" + api + "/" + version + "?access_token=" + url.QueryEscape(token.AccessToken)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	payload, err := youzanPayload(raw)
	if err != nil {
		return nil, err
	}
	code := payload["code"]
	codeOK := code == nil || code == float64(200)
	if status < 200 || status >= 300 || payload["success"] == false || !codeOK {
		return nil, youzanAPIError(status, payload)
	}
	if payload["data"] == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Youzan returned an invalid data payload")
	}

	return payload["data"], nil
}

func youzanPayload(raw []byte) (map[string]any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}, nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Youzan returned invalid JSON")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Youzan returned invalid JSON")
	}

	return record, nil
}

func youzanTokenError(status int, payload map[string]any, validate bool) error {
	message := youzanMessage(payload, "Youzan rejected the application credentials")
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if validate {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusUnauthorized, message)
}

func youzanAPIError(status int, payload map[string]any) error {
	message := youzanMessage(payload, "Youzan API request failed")
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || payload["code"] == float64(40010) {
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func youzanMessage(payload map[string]any, fallback string) string {
	for _, field := range []string{"message", "msg"} {
		if text, ok := payload[field].(string); ok && text != "" {
			return text
		}
	}

	return fallback
}

func youzanObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s payload is invalid", label)
	}

	return record, nil
}

func youzanObjectArray(value any, label string) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s payload is invalid", label)
	}
	out := make([]any, 0, len(array))
	for _, item := range array {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s payload is invalid", label)
		}
		out = append(out, item)
	}

	return out, nil
}

func youzanNonNegativeInteger(value any, label string) (int64, error) {
	number, ok := value.(float64)
	if !ok || number < 0 || number != float64(int64(number)) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s payload is invalid", label)
	}

	return int64(number), nil
}

func youzanOptionalString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func youzanCompactBody(fields map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil {
			continue
		}
		if number, ok := value.(float64); ok && number != float64(int64(number)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer", key)
		}
		out[key] = value
	}

	return out, nil
}

func youzanPageWindow(input map[string]any, defaultPageSize, maximum int) (int, int, error) {
	page, err := youzanInteger(input["page"], 1)
	if err != nil {
		return 0, 0, err
	}
	pageSize, err := youzanInteger(input["pageSize"], defaultPageSize)
	if err != nil {
		return 0, 0, err
	}
	if maximum > 0 && page*pageSize > maximum {
		return 0, 0, contract.Errorf(contract.ErrInvalidInput, "page multiplied by pageSize cannot exceed %d", maximum)
	}

	return page, pageSize, nil
}

func youzanInteger(value any, fallback int) (int, error) {
	if value == nil {
		return fallback, nil
	}
	number, ok := value.(float64)
	if !ok || number != float64(int64(number)) {
		return 0, contract.Errorf(contract.ErrInvalidInput, "value must be an integer")
	}

	return int(number), nil
}

func youzanOrderTimePairs(input map[string]any) error {
	for _, pair := range [][2]string{
		{"createdAfter", "createdBefore"},
		{"updatedAfter", "updatedBefore"},
		{"completedAfter", "completedBefore"},
	} {
		if (input[pair[0]] != nil) != (input[pair[1]] != nil) {
			return contract.Errorf(contract.ErrInvalidInput, "%s and %s must be provided together", pair[0], pair[1])
		}
	}

	return nil
}

// youzanProxy forwards caller requests to the Youzan API with the access token
// as a query parameter, reusing the bounded generic proxy.
type youzanProxy struct {
	executor *youzanExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewYouzanProxy() *youzanProxy {
	return &youzanProxy{
		executor: NewYouzanExecutor(),
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
}

func (p *youzanProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readYouzanCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := p.executor.token(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("access_token", token.AccessToken)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Youzan Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
