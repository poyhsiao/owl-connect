package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const smartleadAIAPIBaseURL = "https://server.smartlead.ai/api/v1"

type smartleadAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSmartleadAIExecutor() *smartleadAIExecutor {
	return &smartleadAIExecutor{client: http.DefaultClient, baseURL: smartleadAIAPIBaseURL}
}

func (e *smartleadAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Smartlead", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var path string
	query := url.Values{}
	query.Set("api_key", secret)
	switch strings.TrimPrefix(req.ActionID, "smartlead_ai.") {
	case "list_campaigns":
		path = "/campaigns/"
		smartleadAISetQuery(query, input, "client_id", "include_tags")
	case "get_campaign":
		id, ok, err := providers.ProviderOptionalInt(input, "campaign_id")
		if err != nil || !ok || id < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "campaign_id must be a positive integer.")
		}
		path = "/campaigns/" + strconv.Itoa(id)
		smartleadAISetQuery(query, input, "include_tags")
	case "list_email_accounts":
		path = "/email-accounts/"
		smartleadAISetQuery(query, input, "offset", "limit", "isInUse", "emailWarmupStatus", "isSmtpSuccess",
			"isWarmupBlocked", "esp", "username", "client_id", "fetch_campaigns")
	case "list_campaign_leads":
		id, ok, err := providers.ProviderOptionalInt(input, "campaign_id")
		if err != nil || !ok || id < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "campaign_id must be a positive integer.")
		}
		path = "/campaigns/" + strconv.Itoa(id) + "/leads"
		smartleadAISetQuery(query, input, "offset", "limit", "status", "lead_category_id", "emailStatus",
			"created_at_gt", "last_sent_time_gt", "event_time_gt")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Smartlead")
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}

	switch strings.TrimPrefix(req.ActionID, "smartlead_ai.") {
	case "list_campaigns", "list_email_accounts":
		items := smartleadAIUnwrapArray(payload)
		key := "campaigns"
		if strings.HasSuffix(req.ActionID, "list_email_accounts") {
			key = "email_accounts"
		}
		return map[string]any{key: items, "raw": payload}, nil
	case "get_campaign":
		record := payload
		if object, ok := payload.(map[string]any); ok {
			if data, ok := object["data"].(map[string]any); ok {
				record = data
			}
		}
		if _, ok := record.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Smartlead returned an invalid campaign payload.")
		}
		return map[string]any{"campaign": record, "raw": payload}, nil
	case "list_campaign_leads":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Smartlead returned an invalid leads payload.")
		}
		data, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Smartlead response missing data.")
		}
		return map[string]any{
			"total_leads": smartleadAINullableInt(record["total_leads"]),
			"offset":      smartleadAINullableInt(record["offset"]),
			"limit":       smartleadAINullableInt(record["limit"]),
			"leads":       data,
			"raw":         payload,
		}, nil
	}
	return payload, nil
}

func smartleadAISetQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		value := input[key]
		if value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(key, typed)
			}
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case int, float64:
			query.Set(key, providers.ProviderStringValue(typed))
		}
	}
}

func smartleadAIUnwrapArray(payload any) []any {
	if items, ok := payload.([]any); ok {
		return items
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, key := range []string{"campaigns", "data"} {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}
	return []any{}
}

func smartleadAINullableInt(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		if number, err := strconv.Atoi(text); err == nil {
			return number
		}
		return nil
	}
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}
	return nil
}
