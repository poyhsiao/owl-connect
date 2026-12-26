package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lunoDefaultBaseURL = "https://api.luno.com"

// lunoExecutor implements Luno ticker, order, trade, and balance actions.
type lunoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLunoExecutor() *lunoExecutor {
	return &lunoExecutor{client: http.DefaultClient, baseURL: lunoDefaultBaseURL}
}

func (e *lunoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := lunoReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.KeyID+":"+credential.APIKey))

	path, query, err := lunoRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": basic},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, lunoErrorMessage(raw, status)), credential.APIKey)
	}

	return providers.ProviderJSONValue(raw)
}

type lunoCredential struct {
	APIKey string `json:"apiKey"`
	KeyID  string `json:"keyId"`
}

func lunoReadCredential(credentials string) (lunoCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Luno")
	if err != nil {
		return lunoCredential{}, err
	}
	var credential lunoCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return lunoCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Luno Connection credential must be JSON with apiKey and keyId.")
	}
	credential.APIKey = apiKey
	credential.KeyID = strings.TrimSpace(credential.KeyID)
	if credential.KeyID == "" {
		return lunoCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Luno Connection credential needs a keyId.")
	}

	return credential, nil
}

func lunoRequestSpec(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "luno.get_ticker", "luno.get_top_order_book":
		pair, err := providers.ProviderInputString(input, "pair")
		if err != nil {
			return "", nil, err
		}
		path := "/api/1/ticker"
		if action == "luno.get_top_order_book" {
			path = "/api/1/orderbook_top"
		}
		query.Set("pair", pair)
		return path, query, nil
	case "luno.list_tickers":
		lunoAppendStrings(query, "pair", input["pairs"])
		return "/api/1/tickers", query, nil
	case "luno.list_recent_trades":
		pair, err := providers.ProviderInputString(input, "pair")
		if err != nil {
			return "", nil, err
		}
		query.Set("pair", pair)
		if since, ok, err := providers.ProviderOptionalInt(input, "since"); err != nil || ok {
			if err != nil || since < 0 {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "since must be a non-negative integer.")
			}
			query.Set("since", strconv.Itoa(since))
		}
		return "/api/1/trades", query, nil
	case "luno.get_balances":
		lunoAppendStrings(query, "assets", input["assets"])
		return "/api/1/balance", query, nil
	case "luno.list_orders":
		if state := providers.ProviderOptionalString(input, "state"); state != "" {
			if state != "PENDING" && state != "COMPLETE" {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "state must be PENDING or COMPLETE.")
			}
			query.Set("state", state)
		}
		if pair := providers.ProviderOptionalString(input, "pair"); pair != "" {
			query.Set("pair", pair)
		}
		if before, ok, err := providers.ProviderOptionalInt(input, "created_before"); err != nil || ok {
			if err != nil || before < 0 {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "created_before must be a non-negative integer.")
			}
			query.Set("created_before", strconv.Itoa(before))
		}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok {
			if err != nil || limit <= 0 {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		return "/api/1/listorders", query, nil
	case "luno.get_order":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", nil, err
		}
		return "/api/1/orders/" + providers.JSEncode(id), query, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func lunoAppendStrings(query url.Values, key string, value any) {
	items, _ := value.([]any)
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			query.Add(key, text)
		}
	}
}

func lunoErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Luno")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"error", "message"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return http.StatusText(status)
}
