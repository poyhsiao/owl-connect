package comms

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const teltelBaseURL = "https://api.teltel.io/v2"

type teltelExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTeltelExecutor() *teltelExecutor {
	return &teltelExecutor{client: http.DefaultClient, baseURL: teltelBaseURL}
}

func (e *teltelExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "TelTel",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("X-API-KEY", ""),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "teltel.send_sms":
				for _, key := range []string{"from", "to", "message"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			case "teltel.get_sms_report":
				_, err := providers.ProviderInputString(input, "messageId")
				return err
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action != "teltel.send_sms" {
				return input, nil
			}
			return map[string]any{"data": providers.ProviderPickMap(input, "from", "to", "message", "callback")}, nil
		},
		ResolvePath: func(_, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__ID__") {
				return path, nil
			}
			id, err := providers.ProviderInputString(input, "messageId")
			if err != nil {
				return "", err
			}
			return strings.ReplaceAll(path, "__ID__", providers.JSEncode(id)), nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			data := payload
			if object, ok := payload.(map[string]any); ok {
				data = object["data"]
			}
			switch action {
			case "teltel.get_account_balance":
				items, ok := data.([]any)
				if !ok || len(items) == 0 {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TelTel response missing balance data.")
				}
				balance, ok := items[0].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TelTel response missing balance data.")
				}
				return map[string]any{
					"credit":      teltelNumber(balance["credit"]),
					"creditLimit": teltelNumber(balance["credit_limit"]),
					"balance":     teltelNumber(balance["balance"]),
				}, nil
			case "teltel.send_sms":
				object, ok := data.(map[string]any)
				if !ok || object["id"] == nil {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TelTel response missing message id.")
				}
				return map[string]any{"messageId": providers.ProviderStringValue(object["id"])}, nil
			case "teltel.list_sms_reports":
				items, ok := data.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TelTel response missing reports data.")
				}
				reports := make([]any, 0, len(items))
				for _, item := range items {
					object, ok := item.(map[string]any)
					if !ok {
						return nil, contract.Errorf(contract.ErrProviderRequest, "TelTel response contains an invalid report.")
					}
					reports = append(reports, teltelReport(object))
				}
				return map[string]any{"reports": reports}, nil
			case "teltel.get_sms_report":
				object, ok := data.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TelTel response missing report data.")
				}
				return teltelReport(object), nil
			}
			return payload, nil
		},
		Routes: map[string]providers.RESTRoute{
			"teltel.get_account_balance": {Path: "/account/balance"},
			"teltel.send_sms":            {Method: http.MethodPost, Path: "/sms/text", ForwardInput: true},
			"teltel.list_sms_reports":    {Path: "/sms/reports", Query: []string{"limit", "offset", "fields", "sort", "filter"}},
			"teltel.get_sms_report":      {Path: "/sms/reports/__ID__", Query: []string{"fields"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func teltelReport(object map[string]any) map[string]any {
	if object["id"] == nil {
		return map[string]any{}
	}
	return map[string]any{
		"messageId":     providers.ProviderStringValue(object["id"]),
		"from":          object["from"],
		"to":            object["to"],
		"state":         object["state"],
		"detailedState": object["detailed_state"],
		"createdAt":     object["created_at"],
		"deliveredAt":   object["delivered"],
		"multipart":     object["multipart"],
		"parts":         teltelNullableInt(object["parts"]),
		"price":         teltelNullableNumber(object["price"]),
		"totalPrice":    teltelNullableNumber(object["sum"]),
		"message":       object["message"],
		"campaignId":    teltelNullableInt(object["campaign_id"]),
		"errorMessage":  object["error_msg"],
	}
}

func teltelNumber(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case string:
		parsed, _ := strconv.ParseFloat(typed, 64)
		return parsed
	default:
		return 0
	}
}

func teltelNullableNumber(value any) any {
	if value == nil {
		return nil
	}
	return teltelNumber(value)
}

func teltelNullableInt(value any) any {
	if value == nil {
		return nil
	}
	number := teltelNumber(value)
	if float64(int(number)) != number {
		return nil
	}
	return int(number)
}
