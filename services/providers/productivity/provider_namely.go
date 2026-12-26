package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const namelyAPIBaseURL = "https://%s.namely.com/api/v1"

var namelyActionNames = map[string]bool{
	"namely.get_current_profile": true,
	"namely.get_profile":         true,
	"namely.list_profile_fields": true,
	"namely.list_profiles":       true,
}

type namelyExecutor struct {
	client            *http.Client
	baseURLForCompany func(company string) string
}

func NewNamelyExecutor() *namelyExecutor {
	return &namelyExecutor{
		client:            http.DefaultClient,
		baseURLForCompany: func(company string) string { return fmt.Sprintf(namelyAPIBaseURL, company) },
	}
}

func (e *namelyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !namelyActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey  string `json:"apiKey"`
		Company string `json:"company"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Namely Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Namely Connection credential must be JSON with apiKey and company.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Namely Connection credential needs an apiKey.")
	}
	company, err := namelyCompany(credential.Company)
	if err != nil {
		return nil, err
	}

	path, query, err := namelyRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURLForCompany(company) + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": "Bearer " + apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONObject(raw, "Namely")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := namelyErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(message, apiKey)), apiKey)
	}

	return namelyNormalizeResponse(req.ActionID, payload)
}

func namelyCompany(value string) (string, error) {
	company := strings.ToLower(strings.TrimSpace(value))
	if company == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Namely Connection credential needs a company subdomain.")
	}
	if strings.ContainsAny(company, "./") || strings.HasPrefix(company, "-") || strings.HasSuffix(company, "-") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Namely company must be a single subdomain, not a URL.")
	}
	for _, r := range company {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Namely company may only contain lowercase letters, numbers, and hyphens.")
		}
	}
	return company, nil
}

func namelyRequestSpec(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "namely.list_profiles", "namely.list_profile_fields":
		for _, field := range []struct{ input, query string }{{"page", "page"}, {"perPage", "per_page"}} {
			n, ok, err := providers.ProviderOptionalInt(input, field.input)
			if err != nil {
				return "", nil, err
			}
			if ok {
				if n < 1 {
					return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field.input)
				}
				query.Set(field.query, strconv.Itoa(n))
			}
		}
		if action == "namely.list_profiles" {
			return "/profiles", query, nil
		}
		return "/profile_fields", query, nil
	case "namely.get_profile":
		id, err := providers.ProviderInputString(input, "profileId")
		if err != nil {
			return "", nil, err
		}
		return "/profiles/" + providers.JSEncode(id), query, nil
	case "namely.get_current_profile":
		return "/profiles/me", query, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func namelyNormalizeResponse(action string, payload map[string]any) (any, error) {
	switch action {
	case "namely.list_profiles", "namely.list_profile_fields":
		upstreamKey, outputKey := "profile_fields", "profileFields"
		if action == "namely.list_profiles" {
			upstreamKey, outputKey = "profiles", "profiles"
		}
		items, ok := payload[upstreamKey].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Namely returned invalid %s.", upstreamKey)
		}
		result := map[string]any{
			outputKey: items,
			"meta":    namelyNullableObject(payload["meta"]),
			"links":   namelyNullableObject(namelyFirstPresent(payload["links"], payload["_links"])),
			"linked":  namelyNullableObject(payload["linked"]),
			"raw":     payload,
		}
		return result, nil
	case "namely.get_profile", "namely.get_current_profile":
		profile, ok := payload["profile"].(map[string]any)
		if !ok {
			if list, ok := payload["profiles"].([]any); ok {
				for _, item := range list {
					if candidate, ok := item.(map[string]any); ok {
						profile = candidate
						break
					}
				}
			}
		}
		if profile == nil {
			profile = payload
		}
		return map[string]any{
			"profile": profile,
			"linked":  namelyNullableObject(payload["linked"]),
			"raw":     payload,
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func namelyFirstPresent(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func namelyNullableObject(value any) any {
	record, _ := value.(map[string]any)
	if record == nil {
		return nil
	}
	return record
}

func namelyErrorMessage(payload map[string]any, status int) string {
	for _, key := range []string{"message", "error", "error_description"} {
		if value, ok := payload[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	if errors, ok := payload["errors"].([]any); ok {
		for _, item := range errors {
			switch value := item.(type) {
			case string:
				if strings.TrimSpace(value) != "" {
					return value
				}
			case map[string]any:
				if message, ok := value["message"].(string); ok && strings.TrimSpace(message) != "" {
					return message
				}
			}
		}
	}
	return "Namely API request failed with status " + strconv.Itoa(status)
}
