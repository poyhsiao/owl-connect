package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const nutrientDefaultBaseURL = "https://api.nutrient.io"

type nutrientExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNutrientExecutor() *nutrientExecutor {
	return &nutrientExecutor{client: http.DefaultClient}
}

var nutrientActionNames = map[string]bool{
	"nutrient_document_web_services_api.get_account_info":  true,
	"nutrient_document_web_services_api.analyze_build":     true,
	"nutrient_document_web_services_api.create_auth_token": true,
	"nutrient_document_web_services_api.delete_auth_token": true,
}

func (e *nutrientExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nutrientActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Nutrient DWS", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = nutrientDefaultBaseURL
	}

	var method, path string
	var body any
	input := req.Input
	switch req.ActionID {
	case "nutrient_document_web_services_api.get_account_info":
		method, path = http.MethodGet, "/account/info"
	case "nutrient_document_web_services_api.analyze_build":
		instructions, ok := input["instructions"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "instructions must be an object.")
		}
		method, path, body = http.MethodPost, "/analyze_build", instructions
	case "nutrient_document_web_services_api.create_auth_token":
		if expiration, ok, err := providers.ProviderOptionalInt(input, "expirationTime"); err != nil || ok && expiration < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "expirationTime must be at least 1.")
		}
		payload := map[string]any{}
		for _, key := range []string{"allowedOperations", "allowedOrigins", "expirationTime"} {
			if value, ok := input[key]; ok && value != nil {
				payload[key] = value
			}
		}
		if len(payload) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one token option.")
		}
		method, path, body = http.MethodPost, "/tokens", payload
	case "nutrient_document_web_services_api.delete_auth_token":
		tokenID, err := providers.ProviderInputString(input, "tokenId")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodDelete, "/tokens", map[string]string{"id": tokenID}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	message := nutrientErrorMessage(raw)
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		if message == "" {
			message = "Nutrient DWS request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Nutrient DWS response must be an object."), secret)
	}

	switch req.ActionID {
	case "nutrient_document_web_services_api.get_account_info":
		return map[string]any{"account": nutrientNormalizeAccount(object)}, nil
	case "nutrient_document_web_services_api.analyze_build":
		return nutrientNormalizeAnalyzeBuild(object), nil
	case "nutrient_document_web_services_api.create_auth_token":
		id, _ := object["id"].(string)
		accessToken, _ := object["accessToken"].(string)
		return map[string]any{"id": id, "accessToken": accessToken}, nil
	default:
		return map[string]any{"success": true}, nil
	}
}

func nutrientNormalizeAccount(object map[string]any) map[string]any {
	usage, _ := object["usage"].(map[string]any)
	subscriptionType, _ := object["subscriptionType"].(string)
	if subscriptionType != "free" && subscriptionType != "paid" && subscriptionType != "enterprise" {
		subscriptionType = ""
	}
	var signedIn any
	if value, ok := object["signedIn"].(bool); ok {
		signedIn = value
	}
	normalizedUsage := map[string]any{"totalCredits": nil, "usedCredits": nil}
	if usage != nil {
		normalizedUsage["totalCredits"] = providers.ProviderNullableNumber(usage["totalCredits"])
		normalizedUsage["usedCredits"] = providers.ProviderNullableNumber(usage["usedCredits"])
	}
	if subscriptionType == "" {
		return map[string]any{"signedIn": signedIn, "subscriptionType": nil, "usage": normalizedUsage}
	}
	return map[string]any{"signedIn": signedIn, "subscriptionType": subscriptionType, "usage": normalizedUsage}
}

func nutrientNormalizeAnalyzeBuild(object map[string]any) map[string]any {
	features := map[string]any{}
	if required, ok := object["required_features"].(map[string]any); ok {
		for key, raw := range required {
			items, _ := raw.([]any)
			normalized := make([]any, 0, len(items))
			for _, item := range items {
				entry, _ := item.(map[string]any)
				if entry == nil {
					entry = map[string]any{}
				}
				usages := make([]any, 0)
				if arr, ok := entry["usage"].([]any); ok {
					for _, value := range arr {
						usages = append(usages, providers.ProviderStringValue(value))
					}
				}
				normalized = append(normalized, map[string]any{
					"unitCost": providers.ProviderNullableNumber(entry["unit_cost"]),
					"unitType": providers.ProviderNullableString(entry["unit_type"]),
					"units":    providers.ProviderNullableNumber(entry["units"]),
					"cost":     providers.ProviderNullableNumber(entry["cost"]),
					"usage":    usages,
					"raw":      entry,
				})
			}
			features[key] = normalized
		}
	}
	return map[string]any{
		"cost":             providers.ProviderNullableNumber(object["cost"]),
		"requiredFeatures": features,
		"raw":              object,
	}
}

func nutrientErrorMessage(raw []byte) string {
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		return ""
	}
	for _, key := range []string{"details", "message", "error"} {
		if text, ok := object[key].(string); ok && text != "" {
			return text
		}
	}
	return ""
}
