package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var solarwindsOrigins = map[string]string{
	"us": "https://api.samanage.com",
	"eu": "https://apieu.samanage.com",
	"au": "https://apiau.samanage.com",
}

type solarwindsCredential struct {
	APIKey string `json:"apiKey"`
	Region string `json:"region"`
}

type solarwindsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSolarwindsServiceDeskExecutor() *solarwindsExecutor {
	return &solarwindsExecutor{client: http.DefaultClient}
}

func (e *solarwindsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential solarwindsCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SolarWinds Service Desk Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SolarWinds Service Desk Connection credential needs an apiKey.")
	}
	region := strings.TrimSpace(credential.Region)
	if region == "" {
		region = "us"
	}
	baseURL, ok := solarwindsOrigins[region]
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "region must be us, eu, or au")
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "solarwinds_service_desk.")
	method := http.MethodGet
	route := "/incidents.json"
	query := url.Values{}
	var body any
	switch action {
	case "list_incidents":
		for key, value := range input {
			if value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	case "get_incident":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		route = "/incidents/" + providers.JSEncode(id) + ".json"
		if value := input["layout"]; value != nil {
			query.Set("layout", providers.ProviderStringValue(value))
		}
	case "create_incident", "update_incident":
		incident, ok := input["incident"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "incident must be an object")
		}
		body = map[string]any{"incident": incident}
		if action == "create_incident" {
			method = http.MethodPost
		} else {
			id, err := providers.ProviderInputString(input, "id")
			if err != nil {
				return nil, err
			}
			route = "/incidents/" + providers.JSEncode(id) + ".json"
			method = http.MethodPut
		}
	case "delete_incident":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		route = "/incidents/" + providers.JSEncode(id) + ".json"
		method = http.MethodDelete
	case "create_incident_comment":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(input, "body")
		if err != nil {
			return nil, err
		}
		route = "/incidents/" + providers.JSEncode(id) + "/comments.json"
		method = http.MethodPost
		comment := map[string]any{"body": text}
		for _, key := range []string{"is_private", "user_id"} {
			if value, exists := input[key]; exists && value != nil {
				comment[key] = value
			}
		}
		body = map[string]any{"comment": comment}
		if value := input["add_callbacks"]; value != nil {
			query.Set("add_callbacks", providers.ProviderStringValue(value))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + route
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"X-Samanage-Authorization": "Bearer " + apiKey,
		"accept":                   "application/vnd.samanage.v2.1+json",
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Headers:        headers,
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "SolarWinds request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, apiKey)
	}
	if action == "list_incidents" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SolarWinds returned an invalid incident list")
		}
		page := 1
		if value, ok := providers.ProviderInteger(input["page"]); ok {
			page = value
		}
		return map[string]any{
			"incidents":   items,
			"page":        page,
			"per_page":    solarwindsHeaderInt(responseHeader.Get("x-per-page")),
			"total_count": solarwindsHeaderInt(responseHeader.Get("x-total-count")),
			"total_pages": solarwindsHeaderInt(responseHeader.Get("x-total-pages")),
			"link":        responseHeader.Get("link"),
		}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SolarWinds response must be an object")
	}
	if action == "delete_incident" {
		if _, ok := record["deleted_ids"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SolarWinds response is missing deleted_ids")
		}
		return record, nil
	}
	if action == "create_incident_comment" {
		if _, ok := record["comment"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SolarWinds response is missing comment")
		}
		return record, nil
	}
	return map[string]any{"incident": record}, nil
}

func solarwindsHeaderInt(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	value, err := strconv.Atoi(trimmed)
	if err != nil || value < 0 {
		return nil
	}
	return value
}
