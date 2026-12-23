package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const baremetricsBaseURL = "https://api.baremetrics.com"

// baremetricsExecutor implements the Baremetrics billing CRUD actions.
type baremetricsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBaremetricsExecutor() *baremetricsExecutor {
	return &baremetricsExecutor{client: http.DefaultClient, baseURL: baremetricsBaseURL}
}

func (e *baremetricsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "baremetrics.list_sources", "baremetrics.list_customers", "baremetrics.create_customer",
		"baremetrics.update_customer", "baremetrics.list_plans", "baremetrics.create_plan",
		"baremetrics.update_plan", "baremetrics.list_subscriptions", "baremetrics.create_subscription",
		"baremetrics.update_subscription", "baremetrics.cancel_subscription", "baremetrics.list_charges":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Baremetrics", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "baremetrics.list_sources":
		return e.listSources(ctx, auth, secret)
	case "baremetrics.list_customers":
		return e.listCustomers(ctx, auth, secret, req.Input)
	case "baremetrics.create_customer":
		return e.customerMutation(ctx, auth, secret, req.Input, http.MethodPost)
	case "baremetrics.update_customer":
		return e.customerMutation(ctx, auth, secret, req.Input, http.MethodPut)
	case "baremetrics.list_plans":
		return e.listPlans(ctx, auth, secret, req.Input)
	case "baremetrics.create_plan":
		return e.planMutation(ctx, auth, secret, req.Input, http.MethodPost)
	case "baremetrics.update_plan":
		return e.planMutation(ctx, auth, secret, req.Input, http.MethodPut)
	case "baremetrics.list_subscriptions":
		return e.listSubscriptions(ctx, auth, secret, req.Input)
	case "baremetrics.create_subscription":
		return e.subscriptionMutation(ctx, auth, secret, req.Input, http.MethodPost)
	case "baremetrics.update_subscription":
		return e.subscriptionMutation(ctx, auth, secret, req.Input, http.MethodPut)
	case "baremetrics.cancel_subscription":
		return e.cancelSubscription(ctx, auth, secret, req.Input)
	default:
		return e.listCharges(ctx, auth, secret, req.Input)
	}
}

func (e *baremetricsExecutor) listSources(ctx context.Context, auth providers.APIKeyAuth, secret string) (any, error) {
	payload, err := e.request(ctx, auth, secret, http.MethodGet, "/v1/sources", nil, nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"sources": baremetricsArray(payload, "sources"), "raw": payload}, nil
}

func (e *baremetricsExecutor) listCustomers(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	sourceID, err := providers.ProviderInputString(input, "sourceId")
	if err != nil {
		return nil, err
	}
	query := baremetricsQuery(map[string]string{
		"search": providers.ProviderOptionalString(input, "search"),
		"sort":   providers.ProviderOptionalString(input, "sort"),
		"order":  providers.ProviderOptionalString(input, "order"),
	})
	payload, err := e.request(ctx, auth, secret, http.MethodGet, "/v1/"+url.PathEscape(sourceID)+"/customers", query, nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"customers": baremetricsArray(payload, "customers"), "raw": payload}, nil
}

func (e *baremetricsExecutor) customerMutation(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any, method string) (any, error) {
	sourceID, err := providers.ProviderInputString(input, "sourceId")
	if err != nil {
		return nil, err
	}
	path := "/v1/" + url.PathEscape(sourceID) + "/customers"
	if method == http.MethodPut {
		customerOID, err := providers.ProviderInputString(input, "customerOid")
		if err != nil {
			return nil, err
		}
		path += "/" + url.PathEscape(customerOID)
	}

	body := map[string]any{}
	baremetricsSetString(body, "oid", input, "oid")
	baremetricsSetString(body, "name", input, "name")
	baremetricsSetString(body, "email", input, "email")
	baremetricsSetString(body, "notes", input, "notes")
	baremetricsSetString(body, "created", input, "created")

	payload, err := e.request(ctx, auth, secret, method, path, nil, body)
	if err != nil {
		return nil, err
	}

	return map[string]any{"customer": baremetricsNullableObject(payload["customer"]), "raw": payload}, nil
}

func (e *baremetricsExecutor) listPlans(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	sourceID, err := providers.ProviderInputString(input, "sourceId")
	if err != nil {
		return nil, err
	}
	query := baremetricsQuery(map[string]string{"search": providers.ProviderOptionalString(input, "search")})
	payload, err := e.request(ctx, auth, secret, http.MethodGet, "/v1/"+url.PathEscape(sourceID)+"/plans", query, nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"plans": baremetricsArray(payload, "plans"), "raw": payload}, nil
}

func (e *baremetricsExecutor) planMutation(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any, method string) (any, error) {
	sourceID, err := providers.ProviderInputString(input, "sourceId")
	if err != nil {
		return nil, err
	}
	path := "/v1/" + url.PathEscape(sourceID) + "/plans"
	if method == http.MethodPut {
		planOID, err := providers.ProviderInputString(input, "planOid")
		if err != nil {
			return nil, err
		}
		path += "/" + url.PathEscape(planOID)
	}

	body := map[string]any{}
	baremetricsSetString(body, "oid", input, "oid")
	baremetricsSetString(body, "name", input, "name")
	baremetricsSetString(body, "currency", input, "currency")
	baremetricsSetNumber(body, "amount", input, "amount")
	baremetricsSetString(body, "interval", input, "interval")
	baremetricsSetNumber(body, "interval_count", input, "intervalCount")
	baremetricsSetNumber(body, "trial_duration", input, "trialDuration")
	baremetricsSetString(body, "trial_duration_unit", input, "trialDurationUnit")

	payload, err := e.request(ctx, auth, secret, method, path, nil, body)
	if err != nil {
		return nil, err
	}

	return map[string]any{"plan": baremetricsNullableObject(payload["plan"]), "raw": payload}, nil
}

func (e *baremetricsExecutor) listSubscriptions(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	sourceID, err := providers.ProviderInputString(input, "sourceId")
	if err != nil {
		return nil, err
	}
	query := baremetricsQuery(map[string]string{
		"customer_oid": providers.ProviderOptionalString(input, "customerOid"),
		"order":        providers.ProviderOptionalString(input, "order"),
	})
	payload, err := e.request(ctx, auth, secret, http.MethodGet, "/v1/"+url.PathEscape(sourceID)+"/subscriptions", query, nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"subscriptions": baremetricsArray(payload, "subscriptions"), "raw": payload}, nil
}

func (e *baremetricsExecutor) subscriptionMutation(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any, method string) (any, error) {
	sourceID, err := providers.ProviderInputString(input, "sourceId")
	if err != nil {
		return nil, err
	}
	path := "/v1/" + url.PathEscape(sourceID) + "/subscriptions"
	if method == http.MethodPut {
		subscriptionOID, err := providers.ProviderInputString(input, "subscriptionOid")
		if err != nil {
			return nil, err
		}
		path += "/" + url.PathEscape(subscriptionOID)
	}

	payload, err := e.request(ctx, auth, secret, method, path, nil, baremetricsSubscriptionBody(input))
	if err != nil {
		return nil, err
	}

	return baremetricsSubscriptionPayload(payload), nil
}

func (e *baremetricsExecutor) cancelSubscription(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	sourceID, err := providers.ProviderInputString(input, "sourceId")
	if err != nil {
		return nil, err
	}
	subscriptionOID, err := providers.ProviderInputString(input, "subscriptionOid")
	if err != nil {
		return nil, err
	}
	canceledAt, err := providers.ProviderInputString(input, "canceledAt")
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, auth, secret, http.MethodPut,
		"/v1/"+url.PathEscape(sourceID)+"/subscriptions/"+url.PathEscape(subscriptionOID)+"/cancel",
		nil, map[string]any{"canceled_at": canceledAt})
	if err != nil {
		return nil, err
	}

	return baremetricsSubscriptionPayload(payload), nil
}

func (e *baremetricsExecutor) listCharges(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	sourceID, err := providers.ProviderInputString(input, "sourceId")
	if err != nil {
		return nil, err
	}
	query := baremetricsQuery(map[string]string{
		"start":            providers.ProviderOptionalString(input, "start"),
		"end":              providers.ProviderOptionalString(input, "end"),
		"subscription_oid": providers.ProviderOptionalString(input, "subscriptionOid"),
		"customer_oid":     providers.ProviderOptionalString(input, "customerOid"),
	})
	payload, err := e.request(ctx, auth, secret, http.MethodGet, "/v1/"+url.PathEscape(sourceID)+"/charges", query, nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"charges": baremetricsArray(payload, "charges"), "raw": payload}, nil
}

func (e *baremetricsExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body map[string]any) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	var payload any
	if body != nil {
		payload = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    payload,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record := baremetricsPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, baremetricsErrorMessage(record)), secret)
	}

	return record, nil
}

func baremetricsQuery(values map[string]string) url.Values {
	query := url.Values{}
	for name, value := range values {
		if value != "" {
			query.Set(name, value)
		}
	}

	return query
}

func baremetricsSetString(body map[string]any, name string, input map[string]any, key string) {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		body[name] = value
	}
}

func baremetricsSetNumber(body map[string]any, name string, input map[string]any, key string) {
	if value, ok, err := providers.ProviderOptionalNumber(input, key); err == nil && ok {
		body[name] = value
	}
}

func baremetricsSubscriptionBody(input map[string]any) map[string]any {
	body := map[string]any{}
	baremetricsSetString(body, "oid", input, "oid")
	baremetricsSetString(body, "started_at", input, "startedAt")
	baremetricsSetString(body, "canceled_at", input, "canceledAt")
	baremetricsSetString(body, "plan_oid", input, "planOid")
	baremetricsSetString(body, "customer_oid", input, "customerOid")
	if addons, ok := input["addons"]; ok {
		body["addons"] = addons
	}
	baremetricsSetNumber(body, "quantity", input, "quantity")
	baremetricsSetNumber(body, "discount", input, "discount")
	baremetricsSetString(body, "occurred_at", input, "occurredAt")

	return body
}

func baremetricsSubscriptionPayload(payload map[string]any) map[string]any {
	return map[string]any{
		"subscription": baremetricsNullableObject(payload["subscription"]),
		"event":        baremetricsNullableObject(payload["event"]),
		"raw":          payload,
	}
}

// baremetricsPayload mirrors the reference decoder: an empty body is an empty
// object, invalid JSON is kept as an error field, and non-objects are dropped.
func baremetricsPayload(raw []byte) map[string]any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}
	}

	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return map[string]any{"error": text}
	}
	record, _ := value.(map[string]any)
	if record == nil {
		return map[string]any{}
	}

	return record
}

func baremetricsErrorMessage(payload map[string]any) string {
	for _, key := range []string{"error", "message"} {
		if message, ok := payload[key].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}

func baremetricsArray(payload map[string]any, key string) []any {
	items, _ := payload[key].([]any)
	if items == nil {
		return []any{}
	}

	return items
}

func baremetricsNullableObject(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return record
}
