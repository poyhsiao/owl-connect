package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const rewiserBaseURL = "https://api.rewiser.io/functions/v1"

type rewiserExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRewiserExecutor() *rewiserExecutor {
	return &rewiserExecutor{client: http.DefaultClient, baseURL: rewiserBaseURL}
}

func (e *rewiserExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Rewiser", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, query := http.MethodGet, "", url.Values{}
	var body any
	switch req.ActionID {
	case "rewiser.get_folders":
		path = "/get-folders"
	case "rewiser.get_recent_transactions":
		if input["folder_mode"] == "single" && providers.ProviderOptionalString(input, "folder_id") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "folder_id is required when folder_mode is single.")
		}
		path = "/get-recent-transactions"
		for _, key := range []string{"folder_mode", "folder_id", "type"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
		query.Set("format", "standard")
	case "rewiser.create_multiple_transactions":
		items, ok := input["transactions"].([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "transactions must be a non-empty array.")
		}
		method, path, body = http.MethodPost, "/create_multiple_transactions", map[string]any{"transactions": items}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(rewiserStatusError(status, payload), secret)
	}
	switch req.ActionID {
	case "rewiser.get_folders":
		folders, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rewiser folders response was not an array.")
		}
		return map[string]any{"folders": folders}, nil
	case "rewiser.get_recent_transactions":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rewiser returned an invalid recent transactions response.")
		}
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rewiser recent transactions response did not include data.")
		}
		count := len(items)
		if integer, ok := providers.ProviderInteger(record["count"]); ok {
			count = integer
		}
		return map[string]any{"success": record["success"], "count": count, "timestamp": record["timestamp"], "transactions": items}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rewiser returned an invalid transaction creation response.")
		}
		out := map[string]any{"raw": record}
		for _, key := range []string{"success", "request_id", "timestamp", "rate_limit_info"} {
			if value, ok := record[key]; ok {
				out[key] = value
			}
		}
		for _, key := range []string{"inserted_count", "failed_count", "duplicate_count", "skipped_count", "total_processed"} {
			count, _ := providers.ProviderInteger(record[key])
			out[key] = count
		}
		for _, key := range []string{"inserted", "duplicates", "skipped"} {
			items, ok := record[key].([]any)
			if !ok {
				items = []any{}
			}
			out[key] = items
		}
		return out, nil
	}
}

func rewiserStatusError(status int, payload any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "Rewiser request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
