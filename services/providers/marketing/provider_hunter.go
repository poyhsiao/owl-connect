package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const hunterBaseURL = "https://api.hunter.io/v2"

// hunterExecutor implements Hunter email, company, enrichment and lead actions.
type hunterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHunterExecutor() *hunterExecutor {
	return &hunterExecutor{client: http.DefaultClient, baseURL: hunterBaseURL}
}

func (e *hunterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method, path, err := hunterRoute(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Hunter", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var body any
	query := url.Values{}
	target := e.baseURL + path
	switch method {
	case http.MethodGet:
		if req.ActionID != "hunter.get_lead" {
			hunterBuildQuery(req.ActionID, req.Input, query)
		}
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
	case http.MethodPost, http.MethodPut:
		body = req.Input
		if req.ActionID == "hunter.update_lead" {
			cleaned := make(map[string]any, len(req.Input))
			for key, value := range req.Input {
				if key != "id" {
					cleaned[key] = value
				}
			}
			body = cleaned
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := hunterPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, hunterMessage(payload, status)), secret)
	}
	if req.ActionID == "hunter.delete_lead" {
		return map[string]any{"id": req.Input["id"], "deleted": true}, nil
	}
	if req.ActionID == "hunter.update_lead" {
		return map[string]any{"id": req.Input["id"], "updated": true}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hunter response must be an object.")
	}
	return record, nil
}

func hunterRoute(action string, input map[string]any) (string, string, error) {
	switch action {
	case "hunter.account_information":
		return http.MethodGet, "/account", nil
	case "hunter.combined_enrichment":
		if err := hunterRequireAny(input, "email", "linkedin_handle"); err != nil {
			return "", "", err
		}
		return http.MethodGet, "/combined/find", nil
	case "hunter.company_enrichment":
		return http.MethodGet, "/companies/find", hunterValidateDomainCompany(input)
	case "hunter.create_lead":
		if _, err := providers.ProviderInputString(input, "email"); err != nil {
			return "", "", err
		}
		if err := hunterValidateLeadFields(input); err != nil {
			return "", "", err
		}
		return http.MethodPost, "/leads", nil
	case "hunter.create_leads_list":
		return http.MethodPost, "/leads_lists", nil
	case "hunter.delete_lead":
		id, err := hunterPositiveID(input)
		if err != nil {
			return "", "", err
		}
		return http.MethodDelete, "/leads/" + id, nil
	case "hunter.discover_companies":
		query, _ := input["query"].(string)
		filters, _ := input["filters"].(map[string]any)
		if strings.TrimSpace(query) == "" && len(filters) == 0 {
			return "", "", contract.Errorf(contract.ErrInvalidInput, "query or non-empty filters must be provided.")
		}
		return http.MethodPost, "/discover", nil
	case "hunter.domain_search":
		if err := hunterValidateDomainCompany(input); err != nil {
			return "", "", err
		}
		if err := hunterValidateRanges(input, map[string][2]int{"limit": {1, 100}, "offset": {0, 100000}}); err != nil {
			return "", "", err
		}
		return http.MethodGet, "/domain-search", nil
	case "hunter.email_count":
		if err := hunterValidateDomainCompany(input); err != nil {
			return "", "", err
		}
		return http.MethodGet, "/email-count", nil
	case "hunter.email_finder":
		if !hunterNonEmpty(input, "domain") && !hunterNonEmpty(input, "company") && !hunterNonEmpty(input, "linkedin_handle") {
			return "", "", contract.Errorf(contract.ErrInvalidInput, "domain, company, or linkedin_handle must be provided.")
		}
		if !hunterNonEmpty(input, "linkedin_handle") && !hunterNonEmpty(input, "full_name") &&
			!(hunterNonEmpty(input, "first_name") && hunterNonEmpty(input, "last_name")) {
			return "", "", contract.Errorf(contract.ErrInvalidInput, "full_name, first_name and last_name, or linkedin_handle must be provided.")
		}
		if err := hunterValidateRanges(input, map[string][2]int{"max_duration": {3, 20}}); err != nil {
			return "", "", err
		}
		return http.MethodGet, "/email-finder", nil
	case "hunter.email_verifier":
		return http.MethodGet, "/email-verifier", nil
	case "hunter.get_lead":
		id, err := hunterPositiveID(input)
		if err != nil {
			return "", "", err
		}
		return http.MethodGet, "/leads/" + id, nil
	case "hunter.list_custom_attributes":
		return http.MethodGet, "/leads_custom_attributes", nil
	case "hunter.list_leads":
		if err := hunterValidateRanges(input, map[string][2]int{"limit": {1, 1000}, "offset": {0, 100000}}); err != nil {
			return "", "", err
		}
		return http.MethodGet, "/leads", nil
	case "hunter.list_leads_lists":
		if err := hunterValidateRanges(input, map[string][2]int{"limit": {1, 100}, "offset": {0, 100000}}); err != nil {
			return "", "", err
		}
		return http.MethodGet, "/leads_lists", nil
	case "hunter.people_enrichment":
		if err := hunterRequireAny(input, "email", "linkedin_handle"); err != nil {
			return "", "", err
		}
		return http.MethodGet, "/people/find", nil
	case "hunter.update_lead":
		id, err := hunterPositiveID(input)
		if err != nil {
			return "", "", err
		}
		if len(input) <= 1 {
			return "", "", contract.Errorf(contract.ErrInvalidInput, "at least one lead field must be provided.")
		}
		if err := hunterValidateLeadFields(input); err != nil {
			return "", "", err
		}
		return http.MethodPut, "/leads/" + id, nil
	case "hunter.upsert_lead":
		if _, err := providers.ProviderInputString(input, "email"); err != nil {
			return "", "", err
		}
		if err := hunterValidateLeadFields(input); err != nil {
			return "", "", err
		}
		return http.MethodPut, "/leads", nil
	default:
		return "", "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func hunterNonEmpty(input map[string]any, key string) bool {
	return strings.TrimSpace(providers.ProviderOptionalString(input, key)) != ""
}

func hunterRequireAny(input map[string]any, keys ...string) error {
	for _, key := range keys {
		if hunterNonEmpty(input, key) {
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "%s must be provided.", strings.Join(keys, " or "))
}

func hunterValidateDomainCompany(input map[string]any) error {
	return hunterRequireAny(input, "domain", "company")
}

func hunterPositiveID(input map[string]any) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil || !ok || value < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
	}
	return strconv.Itoa(value), nil
}

func hunterValidateRanges(input map[string]any, ranges map[string][2]int) error {
	for field, bounds := range ranges {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return err
		}
		if ok && (value < bounds[0] || value > bounds[1]) {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be from %d to %d.", field, bounds[0], bounds[1])
		}
	}
	return nil
}

func hunterValidateLeadFields(input map[string]any) error {
	if err := hunterValidateRanges(input, map[string][2]int{
		"confidence_score": {0, 100}, "leads_list_id": {1, 1000000000},
	}); err != nil {
		return err
	}
	for _, field := range []string{"type", "sync_status"} {
		if text := providers.ProviderOptionalString(input, field); text != "" && field == "type" && text != "personal" && text != "generic" {
			return contract.Errorf(contract.ErrInvalidInput, "type must be personal or generic.")
		}
	}
	return nil
}

func hunterBuildQuery(action string, input map[string]any, query url.Values) {
	for key, value := range input {
		switch value := value.(type) {
		case nil:
			continue
		case string:
			if strings.TrimSpace(value) != "" {
				query.Set(key, value)
			}
		case []any:
			for _, item := range value {
				if text := providers.ProviderStringValue(item); text != "" {
					query.Add(key, text)
				}
			}
		case map[string]any:
			if action == "hunter.list_leads" && key == "custom_attributes" {
				for attr, item := range value {
					query.Set("custom_attributes["+attr+"]", providers.ProviderStringValue(item))
				}
			}
		default:
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	if action == "hunter.list_leads" {
		for _, field := range []string{"sending_status", "verification_status"} {
			if items, ok := input[field].([]any); ok {
				query.Del(field)
				for _, item := range items {
					if text := providers.ProviderStringValue(item); text != "" {
						query.Add(field+"[]", text)
					}
				}
			}
		}
		query.Del("custom_attributes")
	}
}

func hunterPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func hunterMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			if detail, ok := first["details"].(string); ok && strings.TrimSpace(detail) != "" {
				return detail
			}
		}
	}
	if data, ok := record["data"].(map[string]any); ok {
		if message, ok := data["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	return "Hunter request failed with HTTP " + strconv.Itoa(status)
}
