package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const taggunBaseURL = "https://api.taggun.io"

type taggunExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTaggunExecutor() *taggunExecutor {
	return &taggunExecutor{client: http.DefaultClient, baseURL: taggunBaseURL}
}

var taggunReceiptBodyKeys = []string{
	"url", "headers", "extractLineItems", "extractTime", "ipAddress", "near",
	"language", "ignoreMerchantName", "refresh", "incognito", "subAccountId", "referenceId",
}

var taggunValidationBodyKeys = []string{
	"url", "campaignId", "headers", "referenceId", "userId", "subAccountId",
	"incognito", "ipAddress", "near", "language",
}

func (e *taggunExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var route providers.RESTRoute
	transform := func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
		return payload, nil
	}
	switch req.ActionID {
	case "taggun.extract_receipt_simple_url":
		route = providers.RESTRoute{Method: http.MethodPost, Path: "/api/receipt/v1/simple/url", Body: taggunReceiptBodyKeys}
		transform = taggunReceiptTransform
	case "taggun.extract_receipt_verbose_url":
		route = providers.RESTRoute{Method: http.MethodPost, Path: "/api/receipt/v1/verbose/url", Body: taggunReceiptBodyKeys}
		transform = taggunReceiptTransform
	case "taggun.list_campaign_ids":
		route = providers.RESTRoute{Path: "/api/validation/v1/campaign/settings/list"}
		transform = func(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
			items, ok := payload.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Taggun campaign list must be an array.")
			}
			ids := make([]any, 0, len(items))
			for _, item := range items {
				if _, ok := item.(string); !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Taggun campaign id must be a string.")
				}
				ids = append(ids, item)
			}
			return map[string]any{"campaignIds": ids}, nil
		}
	case "taggun.get_campaign_settings":
		route = providers.RESTRoute{
			Path:       "/api/validation/v1/campaign/settings/{campaignId}",
			PathParams: map[string]string{"campaignId": "campaignId"},
		}
		transform = func(_ string, payload any, _ http.Header, input map[string]any) (any, error) {
			campaignID := providers.ProviderOptionalString(input, "campaignId")
			return map[string]any{"campaignId": campaignID, "settings": payload}, nil
		}
	case "taggun.validate_receipt_url":
		route = providers.RESTRoute{Method: http.MethodPost, Path: "/api/validation/v1/campaign/receipt-validation/url", Body: taggunValidationBodyKeys}
		transform = taggunValidationTransform
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec := providers.RESTSpec{
		Label:   "Taggun",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("apikey", ""),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "Taggun request failed with HTTP " + http.StatusText(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			for name := range route.PathParams {
				if _, err := providers.ProviderInputString(input, name); err != nil {
					return err
				}
			}
			if action == "taggun.validate_receipt_url" {
				if _, err := providers.ProviderInputString(input, "url"); err != nil {
					return err
				}
				_, err := providers.ProviderInputString(input, "campaignId")
				return err
			}
			if action == "taggun.extract_receipt_simple_url" || action == "taggun.extract_receipt_verbose_url" {
				_, err := providers.ProviderInputString(input, "url")
				return err
			}
			return nil
		},
		Transform: transform,
		Routes:    map[string]providers.RESTRoute{req.ActionID: route},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func taggunReceiptTransform(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
	receipt, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Taggun receipt response must be an object.")
	}
	out := map[string]any{
		"receipt":             receipt,
		"trackingId":          taggunOptionalString(receipt, "trackingId"),
		"confidenceLevel":     receipt["confidenceLevel"],
		"totalAmount":         taggunExtractedValue(receipt["totalAmount"]),
		"taxAmount":           taggunExtractedValue(receipt["taxAmount"]),
		"merchantName":        taggunExtractedValue(receipt["merchantName"]),
		"merchantCountryCode": taggunExtractedValue(receipt["merchantCountryCode"]),
		"date":                taggunExtractedValue(receipt["date"]),
		"rawText":             taggunRawText(receipt["text"]),
	}
	return out, nil
}

func taggunValidationTransform(_ string, payload any, _ http.Header, _ map[string]any) (any, error) {
	validation, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Taggun validation response must be an object.")
	}
	return map[string]any{
		"validation":        validation,
		"successful":        validation["successful"],
		"failedValidations": taggunStringArray(validation["failedValidations"]),
		"passedValidations": taggunStringArray(validation["passedValidations"]),
		"trackingId":        taggunOptionalString(validation, "trackingId"),
	}, nil
}

func taggunOptionalString(record map[string]any, key string) any {
	if text, ok := record[key].(string); ok {
		return text
	}
	return nil
}

func taggunExtractedValue(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	if data, exists := record["data"]; exists {
		return data
	}
	return nil
}

func taggunRawText(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	if record, ok := value.(map[string]any); ok {
		if text, ok := record["text"].(string); ok {
			return text
		}
		if data, ok := record["data"].(string); ok {
			return data
		}
	}
	return nil
}

func taggunStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
