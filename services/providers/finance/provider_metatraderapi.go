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

const metatraderAPIBaseURL = "https://metatraderapi.cloud/api"

type metaTraderAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMetaTraderAPIExecutor() *metaTraderAPIExecutor {
	return &metaTraderAPIExecutor{client: http.DefaultClient, baseURL: metatraderAPIBaseURL}
}

func (e *metaTraderAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "metatraderapi.list_sessions", "metatraderapi.start_session", "metatraderapi.stop_session",
		"metatraderapi.close_all_sessions", "metatraderapi.get_account_info", "metatraderapi.get_equity",
		"metatraderapi.list_deals", "metatraderapi.list_history_orders", "metatraderapi.get_margin",
		"metatraderapi.list_orders", "metatraderapi.ping_session", "metatraderapi.list_positions",
		"metatraderapi.get_session_status", "metatraderapi.list_symbols", "metatraderapi.get_symbol":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MetaTraderAPI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path, key, arrayField string
	method := http.MethodGet
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "metatraderapi.list_sessions":
		path, key, arrayField = "sessions/", "sessions", "sessions"
	case "metatraderapi.start_session":
		accountID, err := providers.ProviderInputString(req.Input, "accountId")
		if err != nil {
			return nil, err
		}
		password, err := providers.ProviderInputString(req.Input, "password")
		if err != nil {
			return nil, err
		}
		server, err := providers.ProviderInputString(req.Input, "server")
		if err != nil {
			return nil, err
		}
		platform, err := providers.ProviderInputString(req.Input, "platform")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodPost, "sessions/start/", "session"
		body = map[string]any{"account_id": accountID, "password": password, "server": server, "platform": platform}
	case "metatraderapi.close_all_sessions":
		method, path, key = http.MethodPost, "sessions/close-all/", "result"
	case "metatraderapi.get_account_info":
		path, key, arrayField = "sessionPath:account-info/", "accountInfo", ""
	case "metatraderapi.get_equity":
		path, key = "sessionPath:equity/", "equity"
	case "metatraderapi.get_margin":
		path, key = "sessionPath:margin/", "margin"
	case "metatraderapi.list_orders":
		path, key, arrayField = "sessionPath:orders/", "orders", "orders"
	case "metatraderapi.ping_session":
		path, key = "sessionPath:ping/", "ping"
	case "metatraderapi.list_positions":
		path, key, arrayField = "sessionPath:positions/", "positions", "positions"
	case "metatraderapi.get_session_status":
		path, key = "sessionPath:status/", "status"
	case "metatraderapi.list_symbols":
		path, key, arrayField = "sessionPath:symbols/", "symbols", "symbols"
	case "metatraderapi.get_symbol":
		symbol, err := providers.ProviderInputString(req.Input, "symbol")
		if err != nil {
			return nil, err
		}
		path, key = "sessionPath:symbols/"+providers.JSEncode(symbol)+"/", "symbol"
	case "metatraderapi.list_deals", "metatraderapi.list_history_orders":
		suffix := "history/deals/"
		key, arrayField = "deals", "deals"
		if req.ActionID == "metatraderapi.list_history_orders" {
			suffix, key, arrayField = "history/orders/", "orders", "orders"
		}
		path = "sessionPath:" + suffix
		for inputName, queryName := range map[string]string{"dateFrom": "date_from", "dateTo": "date_to"} {
			if text := providers.ProviderOptionalString(req.Input, inputName); text != "" {
				query.Set(queryName, text)
			}
		}
		if daysBack, ok, err := providers.ProviderOptionalInt(req.Input, "daysBack"); err != nil {
			return nil, err
		} else if ok {
			query.Set("days_back", strconv.Itoa(daysBack))
		}
	default:
		method, path, key = http.MethodPost, "sessionPath:stop/", "result"
	}

	if strings.HasPrefix(path, "sessionPath:") {
		sessionID, err := providers.ProviderInputString(req.Input, "sessionId")
		if err != nil {
			return nil, err
		}
		path = "sessions/" + providers.JSEncode(sessionID) + "/" + strings.TrimPrefix(path, "sessionPath:")
	}

	target := strings.TrimRight(e.baseURL, "/") + "/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			message := strings.TrimSpace(string(raw))
			if message == "" {
				message = "MetaTraderAPI request failed."
			}
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
		}
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := metatraderErrorMessage(payload)
		if message == "" {
			message = "MetaTraderAPI request failed."
		}
		if method == http.MethodPost && status >= 500 {
			message += "; the operation may have completed upstream. Check the current session or trading state before retrying."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	if arrayField != "" {
		items, ok := metatraderArray(payload, arrayField)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MetaTraderAPI %s response must contain an array.", arrayField)
		}
		if req.ActionID == "metatraderapi.list_symbols" {
			for _, item := range items {
				if _, ok := item.(string); !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "MetaTraderAPI symbols response must contain only strings.")
				}
			}
		}
		return map[string]any{key: items}, nil
	}
	if payload == nil {
		if req.ActionID == "metatraderapi.start_session" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MetaTraderAPI start session returned an empty response.")
		}
		payload = map[string]any{}
	}
	if object, ok := payload.(map[string]any); ok {
		return map[string]any{key: object}, nil
	}
	return map[string]any{key: payload}, nil
}

func metatraderArray(payload any, field string) ([]any, bool) {
	if array, ok := payload.([]any); ok {
		return array, true
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, false
	}
	array, ok := object[field].([]any)
	return array, ok
}

func metatraderErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"detail", "message", "error"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
