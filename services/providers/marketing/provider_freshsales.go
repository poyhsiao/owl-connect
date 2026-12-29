package marketing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const freshsalesDefaultBaseURL = "https://acme.myfreshworks.com/crm/sales"

type freshsalesExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewFreshsalesExecutor() *freshsalesExecutor {
	return &freshsalesExecutor{client: http.DefaultClient, baseURL: freshsalesDefaultBaseURL}
}

func (e *freshsalesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		BundleAlias string `json:"bundleAlias"`
	}
	spec := providers.RESTSpec{
		Label: "Freshsales",
		Auth:  providers.APIKeyHeader("Authorization", "Token token="),
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Freshsales", providers.APIKeyHeader("Authorization", "Token token="))
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			credential.BundleAlias = ""
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Freshsales Connection credential must be JSON with an apiKey.")
			}
			alias, err := freshsalesBundleAlias(credential.BundleAlias)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			baseURL := "https://" + alias + ".myfreshworks.com/crm/sales"
			if e.overrideBaseURL {
				baseURL = e.baseURL
			}
			return baseURL, auth, secret, nil
		},
		Routes: map[string]providers.RESTRoute{
			"freshsales.list_contact_filters": {Path: "/api/contacts/filters"},
			"freshsales.list_contacts":        {Path: "/api/contacts/view/{viewId}", PathParams: map[string]string{"viewId": "viewId"}},
			"freshsales.get_contact":          {Path: "/api/contacts/{contactId}", PathParams: map[string]string{"contactId": "contactId"}},
			"freshsales.create_contact":       {Method: http.MethodPost, Path: "/api/contacts", ForwardInput: true},
			"freshsales.update_contact":       {Method: http.MethodPut, Path: "/api/contacts/{contactId}", PathParams: map[string]string{"contactId": "contactId"}, ForwardInput: true},
			"freshsales.delete_contact":       {Method: http.MethodDelete, Path: "/api/contacts/{contactId}", PathParams: map[string]string{"contactId": "contactId"}},
		},
		Validate: func(action string, input map[string]any) error {
			if action == "freshsales.list_contacts" {
				if err := freshsalesPositiveInt(input, "viewId"); err != nil {
					return err
				}
				return nil
			}
			if action == "freshsales.get_contact" || action == "freshsales.update_contact" || action == "freshsales.delete_contact" {
				if err := freshsalesPositiveInt(input, "contactId"); err != nil {
					return err
				}
			}
			if action == "freshsales.create_contact" || action == "freshsales.update_contact" {
				if _, ok := input["contact"].(map[string]any); !ok {
					return contract.Errorf(contract.ErrInvalidInput, "contact must be an object.")
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			if action == "freshsales.list_contacts" {
				page, ok, _ := providers.ProviderOptionalInt(input, "page")
				if !ok || page <= 0 {
					page = 1
				}
				query["page"] = fmt.Sprintf("%d", page)
			}
			if action == "freshsales.get_contact" {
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
			return query
		},
		Message:     freshsalesErrorMessage,
		StatusError: freshsalesStatusError,
		Transform: func(action string, payload any, _ http.Header, input map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Freshsales response must be an object.")
			}
			switch action {
			case "freshsales.list_contact_filters":
				return map[string]any{"filters": freshsalesArray(record["filters"])}, nil
			case "freshsales.list_contacts":
				contacts := freshsalesArray(record["contacts"])
				page, ok, _ := providers.ProviderOptionalInt(input, "page")
				if !ok || page <= 0 {
					page = 1
				}
				hasMore := len(contacts) >= 25
				if totalPages, ok := record["meta"].(map[string]any); ok {
					if pages, ok, _ := providers.ProviderOptionalInt(totalPages, "total_pages"); ok {
						hasMore = page < pages
					} else if total, ok, _ := providers.ProviderOptionalInt(totalPages, "total_records"); ok {
						hasMore = page*25 < total
					}
				}
				nextPage := any(nil)
				if hasMore {
					nextPage = page + 1
				}
				return map[string]any{"contacts": contacts, "hasMore": hasMore, "nextPage": nextPage}, nil
			case "freshsales.delete_contact":
				return map[string]any{"deleted": true}, nil
			default:
				contact, ok := record["contact"].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Freshsales contact response is missing contact.")
				}
				return map[string]any{"contact": contact}, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func freshsalesBundleAlias(raw string) (string, error) {
	alias := strings.TrimSpace(raw)
	alias = strings.TrimSuffix(strings.TrimSuffix(alias, ".myfreshworks.com"), "/crm/sales")
	alias = strings.TrimSuffix(alias, ".myfreshworks.com")
	if alias == "" || strings.HasPrefix(alias, "-") || strings.HasSuffix(alias, "-") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshsales requires a valid bundleAlias in the Connection credential.")
	}
	for _, char := range alias {
		if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshsales requires a valid bundleAlias in the Connection credential.")
		}
	}
	return alias, nil
}

func freshsalesPositiveInt(input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok || value <= 0 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return nil
}

func freshsalesArray(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}
	return items
}

func freshsalesErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "description"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	if errors, ok := record["errors"].(map[string]any); ok {
		for _, key := range []string{"message", "field"} {
			if value, ok := errors[key].(string); ok && value != "" {
				return value
			}
		}
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"message", "field"} {
				if value, ok := first[key].(string); ok && value != "" {
					return value
				}
			}
		}
	}
	return fmt.Sprintf("Freshsales request failed with HTTP %d", status)
}

func freshsalesStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
