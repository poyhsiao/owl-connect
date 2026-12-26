package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sendsparkAPIBaseURL = "https://api-gw.sendspark.com"

type sendsparkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSendsparkExecutor() *sendsparkExecutor {
	return &sendsparkExecutor{client: http.DefaultClient, baseURL: sendsparkAPIBaseURL}
}

func (e *sendsparkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "sendspark.")
	switch action {
	case "list_dynamic_campaigns", "get_dynamic_campaign", "create_dynamic_campaign", "add_prospect", "get_prospect_by_email":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey string `json:"apiKey"`
		Values struct {
			UserAPISecret string `json:"userApiSecret"`
		} `json:"values"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.Values.UserAPISecret) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sendspark Connection credential needs an apiKey and userApiSecret.")
	}
	secrets := []string{credential.APIKey, credential.Values.UserAPISecret}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	workspaceID, err := providers.ProviderInputString(input, "workspaceId")
	if err != nil {
		return nil, err
	}
	base := "/v1/workspaces/" + providers.JSEncode(workspaceID)
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch action {
	case "list_dynamic_campaigns":
		path = base + "/dynamics"
		for _, spec := range []struct{ src, dst string }{{"limit", "limit"}, {"offset", "offset"}, {"search", "search"}, {"filters", "filters"}} {
			if value, ok := input[spec.src]; ok && value != nil {
				query.Set(spec.dst, providers.ProviderStringValue(value))
			}
		}
	case "get_dynamic_campaign":
		dynamicID, err := providers.ProviderInputString(input, "dynamicId")
		if err != nil {
			return nil, err
		}
		path = base + "/dynamics/" + providers.JSEncode(dynamicID)
	case "create_dynamic_campaign":
		method = http.MethodPost
		path = base + "/dynamics"
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"name": name}
	case "add_prospect":
		method = http.MethodPost
		dynamicID, err := providers.ProviderInputString(input, "dynamicId")
		if err != nil {
			return nil, err
		}
		path = base + "/dynamics/" + providers.JSEncode(dynamicID) + "/prospect"
		payload := map[string]any{}
		if value, ok := input["processAndAuthorizeCharge"].(bool); ok {
			payload["processAndAuthorizeCharge"] = value
		}
		if value, ok := input["prospect"].(map[string]any); ok {
			payload["prospect"] = value
		}
		if value, ok := input["prospectDepurationConfig"].(map[string]any); ok {
			payload["prospectDepurationConfig"] = value
		}
		if len(payload) > 0 {
			body = payload
		}
	case "get_prospect_by_email":
		dynamicID, err := providers.ProviderInputString(input, "dynamicId")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		path = base + "/dynamics/" + providers.JSEncode(dynamicID) + "/prospects/" + providers.JSEncode(email)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"x-api-key":    credential.APIKey,
		"x-api-secret": credential.Values.UserAPISecret,
		"accept":       "application/json",
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")
		if message == "" {
			message = "Sendspark request failed."
		}
		return nil, providers.ProviderRedactAll(sendsparkStatusError(status, message), secrets...)
	}
	record, ok := payload.(map[string]any)
	if parseErr != nil || !ok {
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Sendspark returned an invalid payload."), secrets...)
	}
	switch action {
	case "list_dynamic_campaigns":
		response, _ := record["response"].(map[string]any)
		if response == nil {
			response = record
		}
		data, _ := response["data"].([]any)
		if data == nil {
			data = []any{}
		}
		pagination, _ := response["pagination"].(map[string]any)
		if pagination == nil {
			pagination = map[string]any{}
		}
		links, _ := response["links"].(map[string]any)
		if links == nil {
			links = map[string]any{}
		}
		return map[string]any{
			"campaigns":  data,
			"pagination": map[string]any{"limit": pagination["limit"], "offset": pagination["offset"], "total": pagination["total"], "raw": pagination},
			"links":      links,
			"raw":        record,
		}, nil
	case "get_dynamic_campaign":
		return map[string]any{"campaign": record, "raw": record}, nil
	case "create_dynamic_campaign":
		campaign := record
		if response, ok := record["response"].(map[string]any); ok {
			if data, ok := response["data"].([]any); ok && len(data) > 0 {
				if entry, ok := data[0].(map[string]any); ok {
					campaign = entry
				}
			}
		}
		return map[string]any{"campaign": campaign, "raw": record}, nil
	case "add_prospect":
		prospects, _ := record["prospectList"].([]any)
		if prospects == nil {
			prospects, _ = record["data"].([]any)
		}
		if prospects == nil {
			prospects = []any{}
		}
		return map[string]any{"prospects": prospects, "raw": record}, nil
	default:
		return map[string]any{"prospect": record, "raw": record}, nil
	}
}

func sendsparkStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
