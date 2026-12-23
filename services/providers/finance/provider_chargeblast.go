package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	chargeblastAPIBaseURL           = "https://api.chargeblast.com"
	chargeblastMaxErrorMessageChars = 300
)

// chargeblastExecutor implements the Chargeblast alert, merchant, order and
// deflection log actions plus the Chargeblast proxy.
type chargeblastExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChargeblastExecutor() *chargeblastExecutor {
	return &chargeblastExecutor{client: http.DefaultClient, baseURL: chargeblastAPIBaseURL}
}

func (e *chargeblastExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chargeblast", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "chargeblast.list_alerts":
		return e.listAlerts(ctx, auth, secret, req.Input)
	case "chargeblast.get_alert":
		return e.getAlert(ctx, auth, secret, req.Input)
	case "chargeblast.update_alert":
		return e.updateAlert(ctx, auth, secret, req.Input)
	case "chargeblast.create_credit_request":
		return e.createCreditRequest(ctx, auth, secret, req.Input)
	case "chargeblast.list_merchants":
		return e.listMerchants(ctx, auth, secret, req.Input)
	case "chargeblast.list_orders":
		return e.listOrders(ctx, auth, secret, req.Input)
	case "chargeblast.get_order":
		return e.getOrder(ctx, auth, secret, req.Input)
	case "chargeblast.list_deflection_logs":
		return e.listDeflectionLogs(ctx, auth, secret, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *chargeblastExecutor) listAlerts(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	query, err := chargeblastPageQuery(input)
	if err != nil {
		return nil, err
	}
	chargeblastSetString(query, "filter", input, "filter")
	payload, err := e.request(ctx, auth, secret, "/api/v2/alerts", http.MethodGet, query, nil)
	if err != nil {
		return nil, err
	}
	record, err := chargeblastRecord(payload, "Chargeblast alerts response")
	if err != nil {
		return nil, err
	}
	alerts, err := chargeblastAlerts(record["alerts"])
	if err != nil {
		return nil, err
	}
	page, err := chargeblastNumber(record["page"], "page")
	if err != nil {
		return nil, err
	}
	total, err := chargeblastNumber(record["total"], "total")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"alerts": alerts,
		"page":   page,
		"per":    chargeblastNullableNumber(record["per"]),
		"total":  total,
		"raw":    record,
	}, nil
}

func (e *chargeblastExecutor) getAlert(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, "/api/v2/alert/"+url.PathEscape(id), http.MethodGet, nil, nil)
	if err != nil {
		return nil, err
	}
	record, err := chargeblastRecord(payload, "Chargeblast alert response")
	if err != nil {
		return nil, err
	}
	alert, err := chargeblastRecord(record["alert"], "Chargeblast alert")
	if err != nil {
		return nil, err
	}
	normalized, err := chargeblastAlert(alert)
	if err != nil {
		return nil, err
	}

	return map[string]any{"alert": normalized, "raw": record}, nil
}

func (e *chargeblastExecutor) updateAlert(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	result, err := providers.ProviderInputString(input, "result")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"result": result}
	if value, ok := input["actionAtExpiration"].(bool); ok {
		body["action_at_expiration"] = value
	}
	payload, err := e.request(ctx, auth, secret, "/api/v2/alerts/update/"+url.PathEscape(id), http.MethodPost, nil, body)
	if err != nil {
		return nil, err
	}

	return map[string]any{"payload": payload}, nil
}

func (e *chargeblastExecutor) createCreditRequest(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	alertID, err := providers.ProviderInputString(input, "alertId")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"alert_id": alertID}
	if comments := providers.ProviderOptionalString(input, "comments"); comments != "" {
		body["comments"] = comments
	}
	payload, err := e.request(ctx, auth, secret, "/api/v2/credit-request/create", http.MethodPost, nil, body)
	if err != nil {
		return nil, err
	}

	return map[string]any{"payload": payload}, nil
}

func (e *chargeblastExecutor) listMerchants(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	query, err := chargeblastPageQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, "/api/v2/merchants", http.MethodGet, query, nil)
	if err != nil {
		return nil, err
	}
	record, err := chargeblastRecord(payload, "Chargeblast merchants response")
	if err != nil {
		return nil, err
	}
	merchants := make([]any, 0)
	for _, item := range chargeblastObjectArray(record["merchants"]) {
		merchant, err := chargeblastMerchant(item)
		if err != nil {
			return nil, err
		}
		merchants = append(merchants, merchant)
	}
	page, err := chargeblastNumber(record["page"], "page")
	if err != nil {
		return nil, err
	}
	total, err := chargeblastNumber(record["total"], "total")
	if err != nil {
		return nil, err
	}

	return map[string]any{"merchants": merchants, "page": page, "total": total, "raw": record}, nil
}

func (e *chargeblastExecutor) listOrders(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	query, err := chargeblastPageQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, "/api/v2/orders", http.MethodGet, query, nil)
	if err != nil {
		return nil, err
	}
	record, err := chargeblastRecord(payload, "Chargeblast orders response")
	if err != nil {
		return nil, err
	}
	page, err := chargeblastNumber(record["page"], "page")
	if err != nil {
		return nil, err
	}
	total, err := chargeblastNumber(record["total"], "total")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"orders": chargeblastStringArray(record["orders"]),
		"page":   page,
		"per":    chargeblastNullableNumber(record["per"]),
		"total":  total,
		"raw":    record,
	}, nil
}

func (e *chargeblastExecutor) getOrder(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, "/api/v2/orders/"+url.PathEscape(id), http.MethodGet, nil, nil)
	if err != nil {
		return nil, err
	}
	record, err := chargeblastRecord(payload, "Chargeblast order response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"order": record, "raw": record}, nil
}

func (e *chargeblastExecutor) listDeflectionLogs(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	query, err := chargeblastPageQuery(input)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if filter, ok := input["filter"].(map[string]any); ok {
		compacted := map[string]any{}
		for _, name := range []string{"startDate", "endDate", "gateway", "status"} {
			if value, ok := filter[name].(string); ok && value != "" {
				compacted[name] = value
			}
		}
		body["filter"] = compacted
	}
	payload, err := e.request(ctx, auth, secret, "/api/v3/deflections/logs", http.MethodGet, query, body)
	if err != nil {
		return nil, err
	}
	record, err := chargeblastRecord(payload, "Chargeblast deflection logs response")
	if err != nil {
		return nil, err
	}
	logs := make([]any, 0)
	for _, item := range chargeblastObjectArray(record["logs"]) {
		request, err := chargeblastRecord(item["request"], "Chargeblast deflection log request")
		if err != nil {
			return nil, err
		}
		response, err := chargeblastRecord(item["response"], "Chargeblast deflection log response")
		if err != nil {
			return nil, err
		}
		logs = append(logs, map[string]any{"request": request, "response": response, "raw": item})
	}
	page, err := chargeblastNumber(record["page"], "page")
	if err != nil {
		return nil, err
	}
	total, err := chargeblastNumber(record["total"], "total")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"logs":  logs,
		"page":  page,
		"per":   chargeblastNullableNumber(record["per"]),
		"total": total,
		"raw":   record,
	}, nil
}

func (e *chargeblastExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path, method string, query url.Values, body any) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		if status >= 300 && status < 400 {
			status = http.StatusBadGateway
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(chargeblastErrorMessage(payload), secret))
	}

	return payload, nil
}

func chargeblastErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"message", "error", "detail"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if serialized, err := json.Marshal(payload); err == nil && len(serialized) > 0 && string(serialized) != "null" {
		text := string(serialized)
		if len(text) > chargeblastMaxErrorMessageChars {
			return text[:chargeblastMaxErrorMessageChars] + "..."
		}

		return text
	}

	return "Chargeblast request failed"
}

func chargeblastPageQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"page", "per"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}

	return query, nil
}

func chargeblastSetString(query url.Values, name string, input map[string]any, key string) {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		query.Set(name, value)
	}
}

func chargeblastRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be a JSON object", label)
	}

	return record, nil
}

func chargeblastObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func chargeblastStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, chargeblastStringValue(item))
	}

	return out
}

func chargeblastStringValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprint(value)
	}
}

func chargeblastAlerts(value any) ([]any, error) {
	items := chargeblastObjectArray(value)
	out := make([]any, 0, len(items))
	for _, item := range items {
		alert, err := chargeblastAlert(item)
		if err != nil {
			return nil, err
		}
		out = append(out, alert)
	}

	return out, nil
}

func chargeblastAlert(input map[string]any) (map[string]any, error) {
	id, ok := input["id"].(string)
	if !ok || id == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chargeblast alert.id is required")
	}

	return map[string]any{
		"id":              id,
		"alertType":       chargeblastNullableString(input["alertType"]),
		"subprovider":     chargeblastNullableString(input["subprovider"]),
		"amount":          chargeblastNullableNumber(input["amount"]),
		"currency":        chargeblastNullableString(input["currency"]),
		"createdAt":       chargeblastNullableString(input["createdAt"]),
		"transactionDate": chargeblastNullableString(input["transactionDate"]),
		"merchantId":      chargeblastNullableString(input["merchantId"]),
		"reasonCode":      chargeblastNullableString(input["reasonCode"]),
		"customerEmail":   chargeblastNullableString(input["customerEmail"]),
		"descriptor":      chargeblastNullableString(input["descriptor"]),
		"card":            chargeblastNullableString(input["card"]),
		"cardBrand":       chargeblastNullableString(input["cardBrand"]),
		"arn":             chargeblastNullableString(input["arn"]),
		"resolvedDate":    chargeblastNullableString(input["resolvedDate"]),
		"resolvedByApi":   chargeblastNullableBoolean(input["resolvedByApi"]),
		"raw":             input,
	}, nil
}

func chargeblastMerchant(input map[string]any) (map[string]any, error) {
	id, ok := input["id"].(string)
	if !ok || id == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chargeblast merchant.id is required")
	}
	name, ok := input["name"].(string)
	if !ok || name == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Chargeblast merchant.name is required")
	}

	return map[string]any{"id": id, "name": name, "raw": input}, nil
}

func chargeblastNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		return text
	}

	return chargeblastStringValue(value)
}

func chargeblastNullableNumber(value any) any {
	if value == nil {
		return nil
	}
	if number, ok := value.(float64); ok {
		return number
	}

	return nil
}

func chargeblastNullableBoolean(value any) any {
	if value == nil {
		return nil
	}
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func chargeblastNumber(value any, field string) (float64, error) {
	if number, ok := value.(float64); ok {
		return number, nil
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "Chargeblast %s must be a number", field)
}

type chargeblastProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewChargeblastProxy() *chargeblastProxy {
	return &chargeblastProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "X-API-Key", apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *chargeblastProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Chargeblast")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": chargeblastAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chargeblast Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
