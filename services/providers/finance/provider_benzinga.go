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

const benzingaBaseURL = "https://api.benzinga.com"

// benzingaExecutor implements the Benzinga market data reads.
type benzingaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBenzingaExecutor() *benzingaExecutor {
	return &benzingaExecutor{client: http.DefaultClient, baseURL: benzingaBaseURL}
}

func (e *benzingaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "benzinga.list_news_channels", "benzinga.list_earnings", "benzinga.list_analyst_ratings", "benzinga.get_consensus_ratings":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Benzinga", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}

	var path, outputKey string
	query := url.Values{}
	switch req.ActionID {
	case "benzinga.list_news_channels":
		path, outputKey = "/api/v2.1/news/channels", "channels"
	case "benzinga.list_earnings":
		path, outputKey = "/api/v2.1/calendar/earnings", "earnings"
		benzingaCalendarQuery(query, req.Input)
	case "benzinga.list_analyst_ratings":
		path, outputKey = "/api/v2.1/calendar/ratings", "ratings"
		benzingaCalendarQuery(query, req.Input)
	case "benzinga.get_consensus_ratings":
		symbol, err := providers.ProviderInputString(req.Input, "symbol")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/api/v1/consensus-ratings", "consensusRatings"
		query.Set("parameters[tickers]", symbol)
	}

	payload, err := e.get(ctx, auth, secret, path, query)
	if err != nil {
		return nil, err
	}

	return map[string]any{outputKey: benzingaArray(payload)}, nil
}

func (e *benzingaExecutor) get(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (any, error) {
	values := url.Values{}
	for name, items := range query {
		values[name] = items
	}
	values.Set(auth.QueryName, auth.QueryValue)
	target := strings.TrimRight(e.baseURL, "/") + path + "?" + values.Encode()

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := benzingaPayload(raw)
	if status < 200 || status >= 300 {
		message := benzingaErrorMessage(payload)
		if message == "" {
			message = "Benzinga request failed with status " + strconv.Itoa(status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func benzingaCalendarQuery(query url.Values, input map[string]any) {
	for name, key := range map[string]string{
		"parameters[tickers]":   "symbol",
		"parameters[date_from]": "dateFrom",
		"parameters[date_to]":   "dateTo",
	} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(name, value)
		}
	}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok {
		query.Set("page", strconv.Itoa(page))
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		query.Set("pagesize", strconv.Itoa(limit))
	}
}

// benzingaPayload decodes a response body. Invalid JSON is returned as text so
// an upstream error body can still be reported, while a successful response
// with invalid JSON becomes a provider error.
func benzingaPayload(raw []byte) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text, contract.Errorf(contract.ErrProviderRequest, "Benzinga returned invalid JSON.")
	}

	return payload, nil
}

func benzingaErrorMessage(payload any) string {
	if message, ok := payload.(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"message", "error", "detail"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}

func benzingaArray(payload any) []any {
	switch typed := payload.(type) {
	case []any:
		items := make([]any, 0, len(typed))
		for _, item := range typed {
			items = append(items, benzingaRecord(item))
		}

		return items
	case map[string]any:
		for _, key := range []string{"data", "result", "results", "channels", "earnings", "ratings"} {
			if value, ok := typed[key].([]any); ok {
				items := make([]any, 0, len(value))
				for _, item := range value {
					items = append(items, benzingaRecord(item))
				}

				return items
			}
		}

		return []any{typed}
	default:
		return []any{}
	}
}

func benzingaRecord(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return map[string]any{"value": value}
}
