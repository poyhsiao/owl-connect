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

const freshserviceDefaultBaseURL = "https://acme.freshservice.com"

type freshserviceExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewFreshserviceExecutor() *freshserviceExecutor {
	return &freshserviceExecutor{client: http.DefaultClient, baseURL: freshserviceDefaultBaseURL}
}

func (e *freshserviceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		Domain      string `json:"domain"`
		WorkspaceID string `json:"workspaceId"`
	}
	spec := providers.RESTSpec{
		Label: "Freshservice",
		Auth:  providers.APIKeyBasic(":X"),
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Freshservice", providers.APIKeyBasic(":X"))
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			credential.Domain = ""
			credential.WorkspaceID = ""
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Freshservice Connection credential must be JSON with an apiKey.")
			}
			domain, err := freshserviceDomain(credential.Domain)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			baseURL := "https://" + domain + ".freshservice.com"
			if e.overrideBaseURL {
				baseURL = e.baseURL
			}
			return baseURL, auth, secret, nil
		},
		Routes: map[string]providers.RESTRoute{
			"freshservice.list_tickets":               {Path: "/api/v2/tickets"},
			"freshservice.get_ticket":                 {Path: "/api/v2/tickets/{ticketId}", PathParams: map[string]string{"ticketId": "ticketId"}, NotFoundAsInvalidInput: true},
			"freshservice.create_ticket":              {Method: http.MethodPost, Path: "/api/v2/tickets", ForwardInput: true},
			"freshservice.list_locations":             {Path: "/api/v2/locations"},
			"freshservice.list_service_catalog_items": {Path: "/api/v2/service_catalog/items"},
			"freshservice.create_service_request":     {Method: http.MethodPost, Path: "/api/v2/service_catalog/items/{itemDisplayId}/place_request", PathParams: map[string]string{"itemDisplayId": "itemDisplayId"}, ForwardInput: true},
		},
		ResolvePath: func(action, path string, input map[string]any) (string, error) {
			if action == "freshservice.list_service_catalog_items" && providers.ProviderOptionalString(input, "searchTerm") != "" {
				return "/api/v2/service_catalog/items/search", nil
			}
			return path, nil
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "freshservice.list_tickets":
				if input["orderType"] != nil && input["orderBy"] == nil {
					return contract.Errorf(contract.ErrInvalidInput, "orderType requires orderBy.")
				}
			case "freshservice.get_ticket":
				if err := freshservicePositiveInt(input, "ticketId"); err != nil {
					return err
				}
			case "freshservice.create_ticket":
				if input["email"] == nil && input["requesterId"] == nil {
					return contract.Errorf(contract.ErrInvalidInput, "create_ticket requires either email or requesterId.")
				}
				for _, key := range []string{"subject", "description"} {
					if providers.ProviderOptionalString(input, key) == "" {
						return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
					}
				}
				for _, key := range []string{"status", "priority"} {
					if err := freshservicePositiveInt(input, key); err != nil {
						return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
					}
				}
			case "freshservice.create_service_request":
				if err := freshservicePositiveInt(input, "itemDisplayId"); err != nil {
					return err
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			switch action {
			case "freshservice.list_tickets", "freshservice.list_locations", "freshservice.list_service_catalog_items":
				page, _, _ := providers.ProviderOptionalInt(input, "page")
				if page <= 0 {
					page = 1
				}
				perPage, _, _ := providers.ProviderOptionalInt(input, "perPage")
				if perPage <= 0 {
					perPage = 30
				}
				query["page"] = fmt.Sprintf("%d", page)
				query["per_page"] = fmt.Sprintf("%d", perPage)
			}
			if action == "freshservice.list_tickets" || action == "freshservice.get_ticket" {
				if list, ok := input["include"].([]any); ok {
					parts := make([]string, 0, len(list))
					for _, item := range list {
						if text, ok := item.(string); ok && text != "" {
							parts = append(parts, text)
						}
					}
					if len(parts) > 0 {
						query["include"] = strings.Join(parts, ",")
					}
				}
			}
			if action == "freshservice.list_tickets" {
				freshserviceQueryString(query, "filter", input["filter"])
				freshserviceQueryString(query, "order_by", input["orderBy"])
				freshserviceQueryString(query, "order_type", input["orderType"])
				freshserviceQueryString(query, "updated_since", input["updatedSince"])
			}
			if action == "freshservice.list_service_catalog_items" {
				freshserviceQueryString(query, "search_term", input["searchTerm"])
			}
			freshserviceQueryString(query, "workspace_id", input["workspaceId"])
			return query
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action == "freshservice.create_ticket" {
				body := freshserviceTicketBody(input)
				body["workspace_id"] = input["workspaceId"]
				return body, nil
			}
			if action == "freshservice.create_service_request" {
				body := map[string]any{}
				for _, key := range []string{"email", "quantity", "customFields"} {
					if value, ok := input[key]; ok {
						body[key] = value
					}
				}
				if value, ok := input["parentTicketId"]; ok {
					body["parent_ticket_id"] = value
				}
				body["workspace_id"] = input["workspaceId"]
				body["itemDisplayId"] = input["itemDisplayId"]
				return body, nil
			}
			return input, nil
		},
		Message:     freshserviceErrorMessage,
		StatusError: freshserviceStatusError,
		Transform: func(action string, payload any, _ http.Header, input map[string]any) (any, error) {
			switch action {
			case "freshservice.list_tickets", "freshservice.list_locations", "freshservice.list_service_catalog_items":
				items, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freshservice list response must be an array.")
				}
				page, _, _ := providers.ProviderOptionalInt(input, "page")
				if page <= 0 {
					page = 1
				}
				perPage, _, _ := providers.ProviderOptionalInt(input, "perPage")
				if perPage <= 0 {
					perPage = 30
				}
				hasMore := len(items) >= perPage
				nextPage := any(nil)
				if hasMore {
					nextPage = page + 1
				}
				key := "tickets"
				if action == "freshservice.list_locations" {
					key = "locations"
				} else if action == "freshservice.list_service_catalog_items" {
					key = "items"
				}
				return map[string]any{key: items, "hasMore": hasMore, "nextPage": nextPage}, nil
			case "freshservice.get_ticket", "freshservice.create_ticket":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freshservice ticket response must be an object.")
				}
				return map[string]any{"ticket": record}, nil
			case "freshservice.create_service_request":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freshservice service request response must be an object.")
				}
				return map[string]any{"serviceRequest": record}, nil
			default:
				return payload, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func freshserviceDomain(raw string) (string, error) {
	domain := strings.TrimSpace(raw)
	domain = strings.TrimPrefix(strings.TrimPrefix(domain, "https://"), "http://")
	domain = strings.TrimRight(domain, "/")
	domain = strings.TrimSuffix(strings.ToLower(domain), ".freshservice.com")
	if domain == "" || strings.HasPrefix(domain, "-") || strings.HasSuffix(domain, "-") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshservice requires a valid domain in the Connection credential.")
	}
	for _, char := range domain {
		if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshservice requires a valid domain in the Connection credential.")
		}
	}
	return domain, nil
}

func freshservicePositiveInt(input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok || value <= 0 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return nil
}

func freshserviceQueryString(query map[string]string, key string, value any) {
	if text := providers.ProviderStringValue(value); text != "" {
		query[key] = text
	}
}

func freshserviceTicketBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, key := range []string{"subject", "description", "status", "priority", "email", "name", "type",
		"category", "subCategory", "dueBy", "frDueBy", "customFields"} {
		if value, ok := input[key]; ok && value != nil {
			upstream := key
			switch key {
			case "subCategory":
				upstream = "sub_category"
			case "dueBy":
				upstream = "due_by"
			case "frDueBy":
				upstream = "fr_due_by"
			case "customFields":
				upstream = "custom_fields"
			}
			body[upstream] = value
		}
	}
	for inputKey, upstream := range map[string]string{
		"requesterId": "requester_id", "source": "source", "impact": "impact", "urgency": "urgency",
		"emailConfigId": "email_config_id", "groupId": "group_id", "responderId": "responder_id",
		"requestedForId": "requested_for_id", "departmentId": "department_id",
		"itemCategory": "item_category",
	} {
		if value, ok := input[inputKey]; ok && value != nil {
			body[upstream] = value
		}
	}
	if tags, ok := input["tags"].([]any); ok {
		body["tags"] = tags
	}
	if ccEmails, ok := input["ccEmails"].([]any); ok {
		body["cc_emails"] = ccEmails
	}
	return body
}

func freshserviceErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "description", "error"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"message", "description"} {
				if value, ok := first[key].(string); ok && value != "" {
					return value
				}
			}
		}
	}
	return fmt.Sprintf("Freshservice request failed with HTTP %d", status)
}

func freshserviceStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
