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

const freshdeskDefaultBaseURL = "https://api.freshdesk.com"

type freshdeskExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewFreshdeskExecutor() *freshdeskExecutor {
	return &freshdeskExecutor{client: http.DefaultClient, baseURL: freshdeskDefaultBaseURL}
}

func (e *freshdeskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		Domain string `json:"domain"`
	}
	spec := providers.RESTSpec{
		Label: "Freshdesk",
		Auth:  providers.APIKeyBasic(":X"),
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Freshdesk", providers.APIKeyBasic(":X"))
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			credential.Domain = ""
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Freshdesk Connection credential must be JSON with an apiKey.")
			}
			domain, err := freshdeskDomain(credential.Domain)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			baseURL := "https://" + domain + ".freshdesk.com"
			if e.overrideBaseURL {
				baseURL = e.baseURL
			}
			return baseURL, auth, secret, nil
		},
		Routes: map[string]providers.RESTRoute{
			"freshdesk.get_account": {Path: "/api/v2/account"},
			"freshdesk.list_tickets": {
				Path: "/api/v2/tickets",
			},
			"freshdesk.get_ticket": {
				Path:                   "/api/v2/tickets/{ticketId}",
				PathParams:             map[string]string{"ticketId": "ticketId"},
				NotFoundAsInvalidInput: true,
			},
			"freshdesk.list_ticket_conversations": {
				Path:                   "/api/v2/tickets/{ticketId}/conversations",
				PathParams:             map[string]string{"ticketId": "ticketId"},
				NotFoundAsInvalidInput: true,
			},
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "freshdesk.list_tickets":
				primary := 0
				for _, key := range []string{"filter", "requesterId", "email", "companyId", "updatedSince"} {
					if input[key] != nil {
						primary++
					}
				}
				if primary > 1 {
					return contract.Errorf(contract.ErrInvalidInput, "list_tickets accepts at most one of filter, requesterId, email, companyId, updatedSince.")
				}
			case "freshdesk.get_ticket", "freshdesk.list_ticket_conversations":
				if err := freshdeskPositiveInt(input, "ticketId"); err != nil {
					return err
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			switch action {
			case "freshdesk.list_tickets":
				freshdeskQueryString(query, "filter", input["filter"])
				freshdeskQueryString(query, "requester_id", input["requesterId"])
				freshdeskQueryString(query, "email", input["email"])
				freshdeskQueryString(query, "company_id", input["companyId"])
				freshdeskQueryString(query, "updated_since", input["updatedSince"])
				freshdeskQueryString(query, "order_by", input["orderBy"])
				freshdeskQueryString(query, "order_type", input["orderType"])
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
				if include, ok := input["include"].([]any); ok {
					parts := make([]string, 0, len(include))
					for _, item := range include {
						if text, ok := item.(string); ok && text != "" {
							parts = append(parts, text)
						}
					}
					if len(parts) > 0 {
						query["include"] = strings.Join(parts, ",")
					}
				}
			case "freshdesk.get_ticket":
				freshdeskQueryString(query, "include", freshdeskIncludeString(input["include"]))
			case "freshdesk.list_ticket_conversations":
				freshdeskQueryString(query, "page", input["page"])
				freshdeskQueryString(query, "per_page", input["perPage"])
			}
			return query
		},
		Message: freshdeskErrorMessage,
		Transform: func(action string, payload any, _ http.Header, input map[string]any) (any, error) {
			switch action {
			case "freshdesk.get_account":
				return map[string]any{"account": payload}, nil
			case "freshdesk.list_tickets":
				tickets, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freshdesk tickets response must be an array.")
				}
				perPage, _, _ := providers.ProviderOptionalInt(input, "perPage")
				if perPage <= 0 {
					perPage = 30
				}
				page, _, _ := providers.ProviderOptionalInt(input, "page")
				if page <= 0 {
					page = 1
				}
				hasMore := len(tickets) >= perPage
				nextPage := any(nil)
				if hasMore {
					nextPage = page + 1
				}
				return map[string]any{"tickets": tickets, "hasMore": hasMore, "nextPage": nextPage}, nil
			case "freshdesk.get_ticket":
				return map[string]any{"ticket": payload}, nil
			case "freshdesk.list_ticket_conversations":
				conversations, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freshdesk conversations response must be an array.")
				}
				return map[string]any{"conversations": conversations}, nil
			default:
				return payload, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func freshdeskDomain(raw string) (string, error) {
	domain := strings.TrimSpace(raw)
	domain = strings.TrimPrefix(strings.TrimPrefix(domain, "https://"), "http://")
	domain = strings.TrimRight(domain, "/")
	domain = strings.TrimSuffix(strings.ToLower(domain), ".freshdesk.com")
	if domain == "" || strings.HasPrefix(domain, "-") || strings.HasSuffix(domain, "-") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshdesk requires a valid domain in the Connection credential.")
	}
	for _, char := range domain {
		if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshdesk requires a valid domain in the Connection credential.")
		}
	}
	return domain, nil
}

func freshdeskPositiveInt(input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok || value <= 0 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return nil
}

func freshdeskQueryString(query map[string]string, key string, value any) {
	switch typed := value.(type) {
	case string:
		if typed != "" {
			query[key] = typed
		}
	case float64:
		query[key] = fmt.Sprintf("%.0f", typed)
	case int:
		query[key] = fmt.Sprintf("%d", typed)
	}
}

func freshdeskIncludeString(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, ",")
}

func freshdeskErrorMessage(payload any, status int) string {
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
	return fmt.Sprintf("Freshdesk request failed with HTTP %d", status)
}
