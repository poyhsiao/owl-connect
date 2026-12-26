package marketing

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cardlyBaseURL = "https://api.card.ly/v2"

// cardlyExecutor implements the Cardly account, media and font actions.
type cardlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCardlyExecutor() *cardlyExecutor {
	return &cardlyExecutor{client: http.DefaultClient, baseURL: cardlyBaseURL}
}

func (e *cardlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "cardly.echo", "cardly.get_balance", "cardly.list_credit_history", "cardly.list_gift_credit_history",
		"cardly.list_media", "cardly.list_fonts", "cardly.list_writing_styles":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cardly", providers.APIKeyHeader("API-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "cardly.echo":
		query := url.Values{}
		if value := providers.ProviderOptionalString(input, "test"); value != "" {
			query.Set("test", value)
		}
		body := map[string]any{}
		if value, ok := input["body"].(map[string]any); ok {
			body = value
		}
		root, err := e.post(ctx, auth, secret, "/echo", query, body)
		if err != nil {
			return nil, err
		}
		data, _ := root["data"].(map[string]any)

		return map[string]any{
			"state":   cardlyObject(root["state"]),
			"method":  cardlyNullableString(data["method"]),
			"url":     cardlyNullableString(data["url"]),
			"headers": cardlyRedact(cardlyObject(data["headers"])),
			"params":  cardlyObject(data["params"]),
			"body":    cardlyObject(data["body"]),
			"raw":     cardlyRedact(root),
		}, nil

	case "cardly.get_balance":
		root, err := e.get(ctx, auth, secret, "/account/balance", nil)
		if err != nil {
			return nil, err
		}
		data, _ := root["data"].(map[string]any)
		var giftCredit any
		if credit, ok := data["giftCredit"].(map[string]any); ok {
			giftCredit = map[string]any{
				"balance":  cardlyNullableNumber(credit["balance"]),
				"currency": cardlyNullableString(credit["currency"]),
				"raw":      credit,
			}
		}

		return map[string]any{
			"state":      cardlyObject(root["state"]),
			"balance":    cardlyNullableNumber(data["balance"]),
			"giftCredit": giftCredit,
			"raw":        root,
		}, nil

	default: // cardly.list_* actions
		path := map[string]string{
			"cardly.list_credit_history":      "/account/credit-history",
			"cardly.list_gift_credit_history": "/account/gift-credit-history",
			"cardly.list_media":               "/media",
			"cardly.list_fonts":               "/fonts",
			"cardly.list_writing_styles":      "/writing-styles",
		}[req.ActionID]
		query, err := cardlyListQuery(input)
		if err != nil {
			return nil, err
		}
		root, err := e.get(ctx, auth, secret, path, query)
		if err != nil {
			return nil, err
		}

		return cardlyPaginated(root), nil
	}
}

func (e *cardlyExecutor) get(
	ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values,
) (map[string]any, error) {
	return e.request(ctx, auth, secret, http.MethodGet, path, query, nil)
}

func (e *cardlyExecutor) post(
	ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values, body map[string]any,
) (map[string]any, error) {
	return e.request(ctx, auth, secret, http.MethodPost, path, query, body)
}

func (e *cardlyExecutor) request(
	ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body map[string]any,
) (map[string]any, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := cardlyPayload(raw)
	if status < 200 || status >= 300 {
		return nil, cardlyStatusError(status, providers.ProviderRedactKey(cardlyErrorMessage(payload), secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cardly returned invalid JSON payload.")
	}

	return record, nil
}

func cardlyListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"limit", "offset"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	for inputName, queryName := range map[string]string{
		"effectiveTimeLt": "effectiveTime.lt", "effectiveTimeLte": "effectiveTime.lte",
		"effectiveTimeGt": "effectiveTime.gt", "effectiveTimeGte": "effectiveTime.gte",
	} {
		if value := providers.ProviderOptionalString(input, inputName); value != "" {
			query.Set(queryName, value)
		}
	}

	return query, nil
}

func cardlyPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return strings.TrimSpace(string(raw))
	}

	return payload
}

func cardlyObject(value any) map[string]any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func cardlyPaginated(root map[string]any) map[string]any {
	data, _ := root["data"].(map[string]any)
	results := make([]any, 0)
	if items, ok := data["results"].([]any); ok {
		results = make([]any, 0, len(items))
		for _, item := range items {
			if record, ok := item.(map[string]any); ok {
				results = append(results, record)
			} else {
				results = append(results, map[string]any{"value": item})
			}
		}
	}
	meta := map[string]any{}
	if raw, ok := data["meta"].(map[string]any); ok {
		for key, value := range raw {
			meta[key] = value
		}
	}
	for _, name := range []string{"limit", "offset", "total"} {
		meta[name] = cardlyNullableInteger(meta[name])
	}

	return map[string]any{
		"state":   cardlyObject(root["state"]),
		"meta":    meta,
		"results": results,
		"raw":     root,
	}
}

func cardlyNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func cardlyNullableNumber(value any) any {
	switch number := value.(type) {
	case float64:
		return number
	case int:
		return number
	}

	return nil
}

func cardlyNullableInteger(value any) any {
	switch number := value.(type) {
	case float64:
		if number == math.Trunc(number) {
			return number
		}
	case int:
		return number
	}

	return nil
}

func cardlyRedact(value any) any {
	switch typed := value.(type) {
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, cardlyRedact(item))
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			if cardlySensitiveName(key) {
				out[key] = "[redacted]"
			} else {
				out[key] = cardlyRedact(child)
			}
		}
		return out
	default:
		return value
	}
}

func cardlySensitiveName(name string) bool {
	normalized := strings.ToLower(name)

	return normalized == "api-key" || normalized == "authorization" || normalized == "cookie" ||
		normalized == "set-cookie" || strings.Contains(normalized, "token") ||
		strings.Contains(normalized, "secret") || strings.Contains(normalized, "password")
}

func cardlyErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	root, _ := payload.(map[string]any)
	if state, ok := root["state"].(map[string]any); ok {
		if text, ok := state["message"].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	for _, name := range []string{"message", "error"} {
		if text, ok := root[name].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func cardlyStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Cardly request failed with status " + strconv.Itoa(status) + "."
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// cardlyProxy forwards caller requests to the Cardly API with the
// connection's API key.
type cardlyProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewCardlyProxy() *cardlyProxy {
	return &cardlyProxy{
		baseURL: cardlyBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "API-Key", apiKey
			},
		},
	}
}

func (p *cardlyProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Cardly")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Cardly Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
