package marketing

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const klazifyBaseURL = "https://www.klazify.com/api"

var klazifyPaths = map[string]string{
	"klazify.categorize_url":         "/categorize",
	"klazify.get_iab_categories":     "/domain_iab_categories",
	"klazify.get_company_data":       "/domain_company",
	"klazify.get_tech_stack":         "/domain_tech",
	"klazify.get_domain_logo":        "/domain_logo",
	"klazify.get_domain_expiration":  "/domain_expiration",
	"klazify.get_social_media_links": "/domain_social_media",
	"klazify.get_similar_domains":    "/similar_domain",
}

// klazifyExecutor implements the Klazify domain intelligence lookup actions.
type klazifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKlazifyExecutor() *klazifyExecutor {
	return &klazifyExecutor{client: http.DefaultClient, baseURL: klazifyBaseURL}
}

func (e *klazifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := klazifyPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Klazify", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	lookupURL, err := providers.ProviderInputString(req.Input, "url")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"url": lookupURL}
	if value, ok, err := klazifyOptionalBool(req.Input, "refresh"); err != nil {
		return nil, err
	} else if ok {
		body["refresh"] = value
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json", "Content-Type": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klazify returned a non-object payload.")
	}
	if status < 200 || status >= 300 || object["success"] == false {
		return nil, klazifyStatusError(raw, status, secret)
	}

	domainRaw, _ := object["domain"].(map[string]any)
	if domainRaw == nil {
		domainRaw = map[string]any{}
	}
	socialRaw, _ := domainRaw["social_media"].(map[string]any)
	if socialRaw == nil {
		socialRaw, _ = object["social_media"].(map[string]any)
	}
	objects, _ := object["objects"].(map[string]any)
	companyRaw, _ := objects["company"].(map[string]any)
	company := klazifyCompany(companyRaw)
	domain := map[string]any{
		"domainUrl":  klazifyNullableString(domainRaw["domain_url"]),
		"logoUrl":    klazifyNullableString(domainRaw["logo_url"]),
		"categories": klazifyCategories(domainRaw["categories"]),
		"socialMedia": func() any {
			if socialRaw == nil {
				return nil
			}
			return klazifySocialMedia(socialRaw)
		}(),
		"raw": domainRaw,
	}
	result := map[string]any{
		"success": object["success"] != false,
		"domain":  domain,
		"raw":     object,
	}
	switch req.ActionID {
	case "klazify.categorize_url":
		result["company"] = klazifyNullableObject(company)
		if registration := klazifyRegistration(object["domain_registration_data"]); registration != nil {
			result["domainRegistrationData"] = registration
		}
		result["similarDomains"] = klazifySimilarDomains(object)
	case "klazify.get_company_data":
		result["company"] = klazifyNullableObject(company)
	case "klazify.get_tech_stack":
		result["company"] = klazifyNullableObject(company)
		technologies := []any{}
		if company != nil {
			technologies = company["tech"].([]any)
		}
		result["technologies"] = technologies
	case "klazify.get_domain_expiration":
		result["domainRegistrationData"] = klazifyRegistration(object["domain_registration_data"])
	case "klazify.get_social_media_links":
		result["socialMedia"] = result["domain"].(map[string]any)["socialMedia"]
	case "klazify.get_similar_domains":
		result["similarDomains"] = klazifySimilarDomains(object)
		if usage, ok := object["api_usage"].(map[string]any); ok {
			result["apiUsage"] = map[string]any{
				"remainingApiCalls": klazifyNullableNumber(usage["remaining_api_calls"]),
				"thisMonthApiCalls": klazifyNullableNumber(usage["this_month_api_calls"]),
				"raw":               usage,
			}
		} else {
			result["apiUsage"] = nil
		}
	}

	return result, nil
}

func klazifyOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch typed := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return typed, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func klazifyNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func klazifyNullableNumber(value any) any {
	if _, ok := value.(float64); ok {
		return value
	}

	return nil
}

func klazifyNullableObject(value map[string]any) any {
	if value == nil {
		return nil
	}

	return value
}

func klazifyStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			result = append(result, text)
		}
	}

	return result
}

func klazifyFirstString(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}

	return nil
}

func klazifyCategories(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		raw, ok := item.(map[string]any)
		if !ok {
			raw = map[string]any{}
		}
		result = append(result, map[string]any{
			"name":        klazifyFirstString(raw, "name"),
			"confidence":  klazifyNullableNumber(raw["confidence"]),
			"iabCategory": klazifyFirstString(raw, "IAB", "IAB12", "iab"),
			"raw":         raw,
		})
	}

	return result
}

func klazifySocialMedia(raw map[string]any) map[string]any {
	result := map[string]any{"raw": raw}
	for key, aliases := range map[string][]string{
		"facebookUrl":  {"facebook_url", "facebook"},
		"twitterUrl":   {"twitter_url", "twitter"},
		"instagramUrl": {"instagram_url", "instagram"},
		"youtubeUrl":   {"youtube_url", "youtube"},
		"linkedinUrl":  {"linkedin_url", "linkedin"},
		"githubUrl":    {"github_url", "github"},
		"pinterestUrl": {"pinterest_url", "pinterest"},
		"mediumUrl":    {"medium_url", "medium"},
	} {
		result[key] = klazifyFirstString(raw, aliases...)
	}

	return result
}

func klazifyCompany(raw map[string]any) map[string]any {
	if raw == nil {
		return nil
	}
	tech := klazifyStringArray(raw["tech_stack"])
	if len(tech) == 0 {
		tech = klazifyStringArray(raw["tech"])
	}
	return map[string]any{
		"name":           klazifyNullableString(raw["name"]),
		"city":           klazifyNullableString(raw["city"]),
		"stateCode":      klazifyFirstString(raw, "stateCode", "state_code"),
		"countryCode":    klazifyFirstString(raw, "countryCode", "country_code"),
		"employeesRange": klazifyFirstString(raw, "employeesRange", "employees_range"),
		"revenue":        klazifyNullableStringOrNumber(raw["revenue"]),
		"raised":         klazifyNullableStringOrNumber(raw["raised"]),
		"tags":           klazifyStringArray(raw["tags"]),
		"tech":           tech,
		"raw":            raw,
	}
}

func klazifyNullableStringOrNumber(value any) any {
	switch value.(type) {
	case string, float64:
		return value
	default:
		return nil
	}
}

func klazifyRegistration(value any) any {
	raw, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return map[string]any{
		"domainAgeDate":            klazifyNullableString(raw["domain_age_date"]),
		"domainAgeDaysAgo":         klazifyNullableNumber(raw["domain_age_days_ago"]),
		"domainExpirationDate":     klazifyNullableString(raw["domain_expiration_date"]),
		"domainExpirationDaysLeft": klazifyNullableNumber(raw["domain_expiration_days_left"]),
		"raw":                      raw,
	}
}

func klazifySimilarDomains(object map[string]any) []any {
	for _, field := range []string{"similar", "similar_domains"} {
		if items := klazifyStringArray(object[field]); len(items) > 0 {
			return items
		}
	}
	if domain, ok := object["domain"].(map[string]any); ok {
		return klazifyStringArray(domain["similar_domains"])
	}

	return []any{}
}

func klazifyStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			for _, field := range []string{"message", "error"} {
				if text, _ := object[field].(string); strings.TrimSpace(text) != "" {
					message = text
					break
				}
			}
		}
	}
	if message == "" {
		message = "Klazify request failed with HTTP " + strconv.Itoa(status)
	}
	message = providers.ProviderRedactKey(message, secret)
	lowered := strings.ToLower(message)
	if status == http.StatusTooManyRequests || strings.Contains(lowered, "rate limit") {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}

	return providers.ProviderStatusError(status, message)
}
