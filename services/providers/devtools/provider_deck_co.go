package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const deckCoAPIBaseURL = "https://api.deck.co/v2"

type deckCoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDeckCoExecutor() *deckCoExecutor {
	return &deckCoExecutor{client: http.DefaultClient, baseURL: deckCoAPIBaseURL}
}

var deckCoActionNames = map[string]bool{
	"deck_co.test_api_key":  true,
	"deck_co.list_agents":   true,
	"deck_co.get_agent":     true,
	"deck_co.list_sources":  true,
	"deck_co.get_source":    true,
	"deck_co.create_source": true,
}

func (e *deckCoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !deckCoActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Deck.co", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var query url.Values
	var body any
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	switch req.ActionID {
	case "deck_co.test_api_key":
		path = "/test"
	case "deck_co.list_agents", "deck_co.list_sources":
		if req.ActionID == "deck_co.list_agents" {
			path = "/agents"
		} else {
			path = "/sources"
		}
		query = url.Values{}
		value, ok, err := providers.ProviderOptionalInt(req.Input, "limit")
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set("limit", deckCoNumber(float64(value)))
		}
		if cursor := providers.ProviderOptionalString(req.Input, "cursor"); cursor != "" {
			query.Set("cursor", cursor)
		}
	case "deck_co.get_agent":
		id, err := providers.ProviderInputString(req.Input, "agent_id")
		if err != nil {
			return nil, err
		}
		path = "/agents/" + providers.JSEncode(id)
	case "deck_co.get_source":
		id, err := providers.ProviderInputString(req.Input, "source_id")
		if err != nil {
			return nil, err
		}
		path = "/sources/" + providers.JSEncode(id)
	case "deck_co.create_source":
		websiteURL, err := providers.ProviderInputString(req.Input, "website_url")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/sources"
		body = map[string]any{"type": "website", "website": map[string]any{"url": websiteURL}}
		if name := providers.ProviderOptionalString(req.Input, "name"); name != "" {
			body.(map[string]any)["name"] = name
		}
		if key := providers.ProviderOptionalString(req.Input, "idempotencyKey"); key != "" {
			headers["Idempotency-Key"] = key
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := deckCoErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	record, _ := payload.(map[string]any)
	switch req.ActionID {
	case "deck_co.test_api_key":
		return record, nil
	case "deck_co.list_agents", "deck_co.list_sources":
		items, _ := record["data"].([]any)
		outputKey := "agents"
		if req.ActionID == "deck_co.list_sources" {
			outputKey = "sources"
		}
		hasMore, _ := record["has_more"].(bool)
		return map[string]any{
			outputKey: items, "hasMore": hasMore,
			"nextCursor": deckCoOptionalString(record["next_cursor"]), "requestId": deckCoOptionalString(record["request_id"]),
		}, nil
	case "deck_co.get_agent":
		return map[string]any{"agent": deckCoObject(payload)}, nil
	case "deck_co.get_source", "deck_co.create_source":
		return map[string]any{"source": deckCoObject(payload)}, nil
	}

	return payload, nil
}

func deckCoObject(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func deckCoOptionalString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	return nil
}

func deckCoErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			if message, ok := first["message"].(string); ok {
				return message
			}
		}
	}

	return ""
}

func deckCoNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
