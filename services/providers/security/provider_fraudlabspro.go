package security

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fraudlabsproDefaultBaseURL = "https://api.fraudlabspro.com/v2"

type fraudlabsproExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFraudlabsproExecutor() *fraudlabsproExecutor {
	return &fraudlabsproExecutor{client: http.DefaultClient, baseURL: fraudlabsproDefaultBaseURL}
}

func (e *fraudlabsproExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "FraudLabs Pro",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyQuery("key"),
		Routes: map[string]providers.RESTRoute{
			"fraudlabspro.screen_order": {
				Method:       http.MethodPost,
				Path:         "/order/screen",
				ForwardInput: true,
				QueryValues:  map[string]string{"format": "json"},
			},
			"fraudlabspro.get_order_result": {
				Method:      http.MethodGet,
				Path:        "/order/result",
				Required:    []string{"id"},
				Query:       []string{"id"},
				QueryValues: map[string]string{"format": "json"},
			},
			"fraudlabspro.feedback_order": {
				Method:      http.MethodPost,
				Path:        "/order/feedback",
				Required:    []string{"id", "action"},
				Body:        []string{"id", "action", "note"},
				QueryValues: map[string]string{"format": "json"},
			},
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			copied := make(map[string]any, len(input)+3)
			fields := map[string]string{
				"ip": "ip", "userOrderId": "user_order_id", "email": "email", "amount": "amount",
				"currency": "currency", "paymentMode": "payment_mode", "firstName": "first_name",
				"lastName": "last_name", "userPhone": "user_phone", "emailHash": "email_hash",
				"emailDomain": "email_domain", "binNo": "bin_no", "quantity": "quantity",
				"couponCode": "coupon_code", "flpChecksum": "flp_checksum",
			}
			for key, value := range input {
				if upstream, ok := fields[key]; ok {
					if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
						continue
					}
					copied[upstream] = value
				} else if _, mapped := fields[key]; !mapped {
					copied[key] = value
				}
			}
			return copied, nil
		},
		InjectAuth: func(call *providers.ProviderCall, auth providers.APIKeyAuth) {
			if call.Method != http.MethodPost {
				return
			}
			parsed, err := url.Parse(call.URL)
			if err != nil {
				return
			}
			query := parsed.Query()
			key := query.Get("key")
			query.Del("key")
			query.Del("format")
			parsed.RawQuery = query.Encode()
			call.URL = parsed.String()
			body, _ := call.Body.(map[string]any)
			if body == nil {
				body = map[string]any{}
			}
			body["key"] = key
			body["format"] = "json"
			call.Body = body
		},
		Message:     fraudlabsproErrorMessage,
		StatusError: fraudlabsproStatusError,
		Transform: func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "FraudLabs Pro returned an unparseable JSON response.")
			}
			if fraudlabsproErrorPayload(record) {
				return nil, fraudlabsproStatusError(http.StatusBadGateway, fraudlabsproErrorMessage(record, http.StatusOK))
			}
			return record, nil
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func fraudlabsproErrorPayload(record map[string]any) bool {
	if record["error"] != nil || record["error_message"] != nil {
		return true
	}
	if status, ok := record["status"].(string); ok && status == "ERROR" {
		return true
	}
	if success, ok := record["success"].(bool); ok && !success {
		return true
	}
	return false
}

func fraudlabsproErrorMessage(payload any, _ int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := record["error_message"].(string); ok && message != "" {
		return message
	}
	if message := providers.ProviderStringValue(record["error"]); message != "" {
		return message
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message := providers.ProviderStringValue(nested["message"]); message != "" {
			return message
		}
		if message := providers.ProviderStringValue(nested["info"]); message != "" {
			return message
		}
	}
	for _, key := range []string{"message", "status"} {
		if value := providers.ProviderStringValue(record[key]); value != "" {
			return value
		}
	}
	return ""
}

func fraudlabsproStatusError(status int, message string) error {
	normalized := strings.ToLower(message)
	if status == http.StatusTooManyRequests || strings.Contains(normalized, "limit") {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound ||
		strings.Contains(normalized, "invalid") || strings.Contains(normalized, "missing") || strings.Contains(normalized, "not found") {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if message == "" {
		message = fmt.Sprintf("FraudLabs Pro request failed with HTTP %d.", status)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
