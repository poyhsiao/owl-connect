package comms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	pingbellDefaultBaseURL        = "https://api.pingbell.io"
	pingbellDefaultWebhookBaseURL = "https://hooks.pingbell.io"
)

type pingbellExecutor struct {
	client         *http.Client
	baseURL        string
	webhookBaseURL string
}

func NewPingbellExecutor() *pingbellExecutor {
	return &pingbellExecutor{
		client:         http.DefaultClient,
		baseURL:        pingbellDefaultBaseURL,
		webhookBaseURL: pingbellDefaultWebhookBaseURL,
	}
}

func pingbellError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if message == "" {
		message = fmt.Sprintf("PingBell request failed with HTTP %d.", status)
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}

func (e *pingbellExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "PingBell", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PingBell Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	switch req.ActionID {
	case "pingbell.list_sources":
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), "/userPingbells", nil),
			Headers: map[string]string{"accept": "application/json", "x-api-key": secret},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, pingbellError(raw, status, secret)
		}
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PingBell returned invalid JSON.")
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PingBell list response was not an array.")
		}
		sources := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "PingBell list response included an invalid item.")
			}
			name, ok := record["name"].(string)
			if !ok || name == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "PingBell source name is invalid.")
			}
			id, ok := providers.ProviderStringValue(record["id"]), record["id"] != nil
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "PingBell source ID is invalid.")
			}
			sources = append(sources, map[string]any{"id": id, "name": name})
		}
		return map[string]any{"sources": sources}, nil
	case "pingbell.ring_source":
		sourceID, err := providers.ProviderInputString(input, "sourceId")
		if err != nil {
			return nil, err
		}
		query := url.Values{"id": {sourceID}}
		if amount, ok, err := providers.ProviderOptionalNumber(input, "amount"); err != nil {
			return nil, err
		} else if ok {
			query.Set("amount", providers.ProviderStringValue(amount))
		}
		if currency := providers.ProviderOptionalString(input, "currency"); currency != "" {
			query.Set("currency", currency)
		}
		if txn := providers.ProviderOptionalString(input, "transactionId"); txn != "" {
			query.Set("transaction_id", txn)
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodPost,
			URL:    providers.ProviderURL(strings.TrimRight(e.webhookBaseURL, "/"), "/log", query),
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, pingbellError(raw, status, secret)
		}
		text := strings.TrimSpace(string(raw))
		if text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PingBell notification response was empty.")
		}
		return map[string]any{"status": text}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}
