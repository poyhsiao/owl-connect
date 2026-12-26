package finance

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const skyfireAPIBaseURL = "https://api.skyfire.xyz"

type skyfireExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSkyfireExecutor() *skyfireExecutor {
	return &skyfireExecutor{client: http.DefaultClient, baseURL: skyfireAPIBaseURL}
}

func (e *skyfireExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Skyfire")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	base := strings.TrimRight(e.baseURL, "/")

	var method, path string
	var body map[string]any
	var transform func(any) (any, error)

	switch req.ActionID {
	case "skyfire.get_all_services":
		path = "/api/v1/directory/services"
		transform = skyfireServices
	case "skyfire.get_services_by_agent":
		agentID, err := providers.ProviderInputString(input, "agentId")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/directory/agents/" + providers.JSEncode(strings.TrimSpace(agentID)) + "/services"
		transform = skyfireServices
	case "skyfire.get_service":
		serviceID, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/directory/services/" + providers.JSEncode(strings.TrimSpace(serviceID))
		transform = func(payload any) (any, error) {
			service, err := skyfireNormalizeService(payload)
			if err != nil {
				return nil, err
			}
			return map[string]any{"service": service}, nil
		}
	case "skyfire.create_token":
		body, err = skyfireTokenBody(input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v1/tokens"
		transform = skyfireToken
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{
		"accept":          "application/json",
		"skyfire-api-key": secret,
		"user-agent":      providers.ProviderUserAgent,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: base + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Skyfire")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	out, err := transform(payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func skyfireTokenBody(input map[string]any) (map[string]any, error) {
	tokenType, err := providers.ProviderInputString(input, "type")
	if err != nil {
		return nil, err
	}
	amount := providers.ProviderOptionalString(input, "tokenAmount")
	sellerServiceID := providers.ProviderOptionalString(input, "sellerServiceId")
	sellerDomain := providers.ProviderOptionalString(input, "sellerDomainOrUrl")
	if (tokenType == "pay" || tokenType == "kya-pay") && amount == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "tokenAmount is required when type is pay or kya-pay.")
	}
	if sellerServiceID == "" && sellerDomain == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "sellerServiceId or sellerDomainOrUrl is required.")
	}
	if sellerServiceID != "" && sellerDomain != "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "sellerServiceId and sellerDomainOrUrl cannot both be set.")
	}
	permissions, ok, err := providers.ProviderStringList(input, "identityPermissions")
	if err != nil {
		return nil, err
	}
	if ok && tokenType != "kya" && tokenType != "kya-pay" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "identityPermissions is only valid for kya or kya-pay tokens.")
	}
	body := providers.ProviderPickMap(input, "buyerTag", "sellerServiceId", "sellerDomainOrUrl")
	body["type"] = tokenType
	if amount != "" {
		body["tokenAmount"] = amount
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "expiresAt"); err != nil {
		return nil, err
	} else if ok {
		body["expiresAt"] = value
	}
	if ok {
		body["identityPermissions"] = permissions
	}
	return body, nil
}

func skyfireServices(payload any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skyfire services response is invalid.")
	}
	items, ok := object["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skyfire services response data is invalid.")
	}
	services := make([]any, 0, len(items))
	for _, item := range items {
		service, err := skyfireNormalizeService(item)
		if err != nil {
			return nil, err
		}
		services = append(services, service)
	}
	return map[string]any{"services": services}, nil
}

func skyfireNormalizeService(payload any) (map[string]any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skyfire service response is invalid.")
	}
	id, _ := object["id"].(string)
	name, _ := object["name"].(string)
	serviceType, _ := object["type"].(string)
	createdAt, _ := object["createdAt"].(string)
	updatedAt, _ := object["updatedAt"].(string)
	if id == "" || name == "" || serviceType == "" || createdAt == "" || updatedAt == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skyfire service response is missing required fields.")
	}
	seller, _ := object["seller"].(map[string]any)
	sellerID, _ := seller["id"].(string)
	sellerName, _ := seller["name"].(string)
	if sellerID == "" || sellerName == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skyfire service seller is invalid.")
	}
	requirement, _ := object["humanIdentityRequirement"].(map[string]any)
	identity := map[string]any{}
	for key, value := range requirement {
		identity[key] = value
	}
	for _, key := range []string{"identityLevels", "organization", "individual"} {
		identity[key] = skyfireStringArray(requirement[key])
	}
	service := map[string]any{
		"id":                       id,
		"name":                     name,
		"description":              object["description"],
		"tags":                     skyfireStringArray(object["tags"]),
		"type":                     serviceType,
		"price":                    object["price"],
		"priceModel":               object["priceModel"],
		"minimumTokenAmount":       object["minimumTokenAmount"],
		"maxTokenTTLSeconds":       object["maxTokenTTLSeconds"],
		"humanIdentityRequirement": identity,
		"seller":                   map[string]any{"id": sellerID, "name": sellerName},
		"openApiSpecUrl":           object["openApiSpecUrl"],
		"acceptedTokens":           skyfireStringArray(object["acceptedTokens"]),
		"createdAt":                createdAt,
		"updatedAt":                updatedAt,
	}
	return service, nil
}

func skyfireStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			out = append(out, text)
		}
	}
	return out
}

func skyfireToken(payload any) (any, error) {
	if text, ok := payload.(string); ok && text != "" {
		return map[string]any{"token": text}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Skyfire token response is invalid.")
	}
	for _, key := range []string{"token", "jwt", "accessToken"} {
		if text, ok := object[key].(string); ok && text != "" {
			return map[string]any{"token": text, "raw": object}, nil
		}
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "Skyfire token response did not include a token.")
}
