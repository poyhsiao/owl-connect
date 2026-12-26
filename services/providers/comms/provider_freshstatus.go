package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const freshstatusDefaultBaseURL = "https://public-api.freshstatus.io/api/v1"

type freshstatusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFreshstatusExecutor() *freshstatusExecutor {
	return &freshstatusExecutor{client: http.DefaultClient, baseURL: freshstatusDefaultBaseURL}
}

func (e *freshstatusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		Subdomain string `json:"subdomain"`
	}
	activeSubdomain := ""
	spec := providers.RESTSpec{
		Label:   "Freshstatus",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyBasic(":X"),
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			credential.Subdomain = ""
			apiKey, err := providers.ParseAPIKeyCredential(credentials, "Freshstatus")
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Freshstatus Connection credential must be JSON with an apiKey.")
			}
			subdomain, err := freshstatusSubdomain(credential.Subdomain)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			// Basic uses "<apiKey>:<subdomain>", both of which are credential-derived secrets.
			auth := providers.APIKeyAuth{
				HeaderName:  "Authorization",
				HeaderValue: providers.RESTBasicAuth(apiKey, ":"+subdomain),
			}
			activeSubdomain = subdomain
			return e.baseURL, auth, apiKey, nil
		},
		Routes: map[string]providers.RESTRoute{
			"freshstatus.list_services":  {Path: "/services/"},
			"freshstatus.get_service":    {Path: "/services/{serviceId}/", PathParams: map[string]string{"serviceId": "serviceId"}},
			"freshstatus.create_service": {Method: http.MethodPost, Path: "/services/", ForwardInput: true},
			"freshstatus.update_service": {Method: http.MethodPatch, Path: "/services/{serviceId}/", PathParams: map[string]string{"serviceId": "serviceId"}, ForwardInput: true},
			"freshstatus.delete_service": {Method: http.MethodDelete, Path: "/services/{serviceId}/", PathParams: map[string]string{"serviceId": "serviceId"}},
			"freshstatus.list_groups":    {Path: "/groups/"},
			"freshstatus.get_group":      {Path: "/groups/{groupId}/", PathParams: map[string]string{"groupId": "groupId"}},
			"freshstatus.create_group":   {Method: http.MethodPost, Path: "/groups/", ForwardInput: true},
			"freshstatus.update_group":   {Method: http.MethodPatch, Path: "/groups/{groupId}/", PathParams: map[string]string{"groupId": "groupId"}, ForwardInput: true},
			"freshstatus.delete_group":   {Method: http.MethodDelete, Path: "/groups/{groupId}/", PathParams: map[string]string{"groupId": "groupId"}},
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "freshstatus.get_service", "freshstatus.update_service", "freshstatus.delete_service":
				if err := freshstatusPositiveInt(input, "serviceId"); err != nil {
					return err
				}
			case "freshstatus.get_group", "freshstatus.update_group", "freshstatus.delete_group":
				if err := freshstatusPositiveInt(input, "groupId"); err != nil {
					return err
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			switch action {
			case "freshstatus.create_service", "freshstatus.update_service":
				body := freshstatusServiceBody(input)
				if action == "freshstatus.update_service" {
					if len(body) == 0 {
						return nil, contract.Errorf(contract.ErrInvalidInput, "at least one mutable service field must be provided.")
					}
					body["serviceId"] = input["serviceId"]
				}
				return body, nil
			case "freshstatus.create_group", "freshstatus.update_group":
				body := freshstatusGroupBody(input)
				if action == "freshstatus.update_group" {
					if len(body) == 0 {
						return nil, contract.Errorf(contract.ErrInvalidInput, "at least one mutable group field must be provided.")
					}
					body["groupId"] = input["groupId"]
				}
				return body, nil
			default:
				return input, nil
			}
		},
		Message: func(payload any, status int) string {
			return providers.ProviderRedactKey(freshstatusErrorMessage(payload, status), activeSubdomain)
		},
		StatusError: func(status int, message string) error {
			return freshstatusStatusError(status, providers.ProviderRedactKey(message, activeSubdomain))
		},
		Transform: func(action string, payload any, _ http.Header, input map[string]any) (any, error) {
			switch action {
			case "freshstatus.list_services", "freshstatus.list_groups":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freshstatus list response must be an object.")
				}
				results, ok := record["results"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freshstatus list results must be an array.")
				}
				count := len(results)
				if c, ok, _ := providers.ProviderOptionalInt(record, "count"); ok {
					count = c
				}
				key := "services"
				if action == "freshstatus.list_groups" {
					key = "groups"
				}
				return map[string]any{
					"count":    count,
					"next":     providers.ProviderNullableString(record["next"]),
					"previous": providers.ProviderNullableString(record["previous"]),
					key:        results,
				}, nil
			case "freshstatus.get_service", "freshstatus.create_service", "freshstatus.update_service",
				"freshstatus.get_group", "freshstatus.create_group", "freshstatus.update_group":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freshstatus response must be an object.")
				}
				if strings.Contains(action, "service") {
					return map[string]any{"service": record}, nil
				}
				return map[string]any{"group": record}, nil
			case "freshstatus.delete_service":
				id, _, _ := providers.ProviderOptionalInt(input, "serviceId")
				return map[string]any{"deleted": true, "serviceId": id}, nil
			case "freshstatus.delete_group":
				id, _, _ := providers.ProviderOptionalInt(input, "groupId")
				return map[string]any{"deleted": true, "groupId": id}, nil
			default:
				return payload, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func freshstatusSubdomain(raw string) (string, error) {
	subdomain := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(subdomain, "https://") || strings.HasPrefix(subdomain, "http://") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshstatus subdomain is invalid.")
	}
	subdomain = strings.TrimSuffix(subdomain, ".freshstatus.io")
	subdomain = strings.ReplaceAll(subdomain, "/", "")
	if subdomain == "" || strings.Contains(subdomain, ".") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshstatus subdomain is invalid.")
	}
	return subdomain, nil
}

func freshstatusPositiveInt(input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok || value < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return nil
}

func freshstatusServiceBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		body["name"] = name
	}
	if description, ok := input["description"].(string); ok {
		body["description"] = description
	}
	if value, ok := input["order"]; ok {
		body["order"] = value
	}
	if value, ok := input["groupId"]; ok {
		body["group"] = value
	}
	if options, ok := input["displayOptions"].(map[string]any); ok {
		body["display_options"] = freshstatusDisplayOptions(options, map[string]string{
			"serviceStartDate": "service_start_date", "uptimeHistoryEnabled": "uptime_history_enabled",
		})
	}
	return body
}

func freshstatusGroupBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		body["name"] = name
	}
	if description, ok := input["description"].(string); ok {
		body["description"] = description
	}
	if value, ok := input["order"]; ok {
		body["order"] = value
	}
	if value, ok := input["parentId"]; ok {
		body["parent"] = value
	}
	if options, ok := input["displayOptions"].(map[string]any); ok {
		body["display_options"] = freshstatusDisplayOptions(options, map[string]string{
			"expandOnLoad": "expand_on_load", "uptimeHistoryEnabled": "uptime_history_enabled",
		})
	}
	return body
}

func freshstatusDisplayOptions(input map[string]any, mapping map[string]string) map[string]any {
	out := map[string]any{}
	for inputKey, upstream := range mapping {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			out[upstream] = value
		}
	}
	return out
}

func freshstatusErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("Freshstatus request failed with HTTP %d", status)
	}
	for _, key := range []string{"detail", "message"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	return fmt.Sprintf("Freshstatus request failed with HTTP %d", status)
}

func freshstatusStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
