package marketing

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

const nyneAIDefaultBaseURL = "https://api.nyne.ai"

type nyneAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNyneAIExecutor() *nyneAIExecutor {
	return &nyneAIExecutor{client: http.DefaultClient}
}

var nyneAIActionNames = map[string]bool{
	"nyne_ai.get_usage":                 true,
	"nyne_ai.submit_person_search":      true,
	"nyne_ai.get_person_search":         true,
	"nyne_ai.submit_person_enrichment":  true,
	"nyne_ai.get_person_enrichment":     true,
	"nyne_ai.submit_company_search":     true,
	"nyne_ai.get_company_search":        true,
	"nyne_ai.submit_company_enrichment": true,
	"nyne_ai.get_company_enrichment":    true,
}

var nyneAIGetPaths = map[string]string{
	"nyne_ai.get_person_search":      "/person/search",
	"nyne_ai.get_company_search":     "/company/search",
	"nyne_ai.get_person_enrichment":  "/person/enrichment",
	"nyne_ai.get_company_enrichment": "/company/enrichment",
}

var nyneAISubmitBodyFields = map[string][]struct{ in, out string }{
	"nyne_ai.submit_person_search": {
		{"query", "query"}, {"limit", "limit"},
		{"showEmails", "show_emails"}, {"showPhoneNumbers", "show_phone_numbers"},
		{"requireEmails", "require_emails"}, {"requirePhoneNumbers", "require_phone_numbers"},
		{"requirePhonesOrEmails", "require_phones_or_emails"}, {"insights", "insights"},
		{"profileScoring", "profile_scoring"}, {"customFilters", "custom_filters"},
		{"cursor", "cursor"}, {"offset", "offset"}, {"requestId", "request_id"},
	},
	"nyne_ai.submit_person_enrichment": {
		{"email", "email"}, {"phone", "phone"}, {"socialMediaUrl", "social_media_url"},
		{"name", "name"}, {"company", "company"}, {"city", "city"}, {"newsfeed", "newsfeed"},
		{"aiEnhancedSearch", "ai_enhanced_search"}, {"strictEmailCheck", "strict_email_check"},
		{"liteEnrich", "lite_enrich"}, {"probabilityScore", "probability_score"},
		{"forceOrganizationRefresh", "force_organization_refresh"}, {"requiredFields", "required_fields"},
	},
	"nyne_ai.submit_company_search": {
		{"query", "query"}, {"limit", "limit"}, {"offset", "offset"},
		{"profileScoring", "profile_scoring"}, {"insights", "insights"},
	},
	"nyne_ai.submit_company_enrichment": {
		{"domain", "domain"}, {"email", "email"}, {"phone", "phone"}, {"socialMediaUrl", "social_media_url"},
	},
}

var nyneAIRequiredAny = map[string][]string{
	"nyne_ai.submit_person_search":      {"query", "customFilters", "cursor", "requestId"},
	"nyne_ai.submit_person_enrichment":  {"email", "phone", "socialMediaUrl", "name"},
	"nyne_ai.submit_company_enrichment": {"domain", "email", "phone", "socialMediaUrl"},
}

func (e *nyneAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nyneAIActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey    string `json:"apiKey"`
		APISecret string `json:"apiSecret"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Nyne.ai Connection credential must be JSON with apiKey and apiSecret.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	if credential.APIKey == "" || credential.APISecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Nyne.ai Connection needs apiKey and apiSecret.")
	}
	secrets := []string{credential.APIKey, credential.APISecret}

	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = nyneAIDefaultBaseURL
	}
	input := req.Input
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any

	switch {
	case req.ActionID == "nyne_ai.get_usage":
		path = "/usage"
		if month, ok, err := providers.ProviderOptionalInt(input, "month"); err != nil || ok && (month < 1 || month > 12) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "month must be between 1 and 12.")
		} else if ok {
			query.Set("month", strconv.Itoa(month))
		}
		if year, ok, err := providers.ProviderOptionalInt(input, "year"); err != nil || ok && (year < 2020 || year > 2030) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "year must be between 2020 and 2030.")
		} else if ok {
			query.Set("year", strconv.Itoa(year))
		}
	case nyneAIGetPaths[req.ActionID] != "":
		path = nyneAIGetPaths[req.ActionID]
		requestID, err := providers.ProviderInputString(input, "requestId")
		if err != nil {
			return nil, err
		}
		query.Set("request_id", requestID)
	case strings.HasPrefix(req.ActionID, "nyne_ai.submit_"):
		method = http.MethodPost
		path = strings.Replace(req.ActionID, "nyne_ai.submit_", "/", 1)
		if path == "/person_search" {
			path = "/person/search"
		} else if path == "/person_enrichment" {
			path = "/person/enrichment"
		} else if path == "/company_search" {
			path = "/company/search"
		} else if path == "/company_enrichment" {
			path = "/company/enrichment"
		}
		if required, ok := nyneAIRequiredAny[req.ActionID]; ok && !nyneAIHasAny(input, required) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s: at least one field is required.", strings.Join(required, ", "))
		}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && limit < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
		}
		if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil || ok && offset < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
		}
		body = map[string]any{}
		for _, pair := range nyneAISubmitBodyFields[req.ActionID] {
			if value, ok := input[pair.in]; ok && value != nil {
				body[pair.out] = value
			}
		}
		if callback := providers.ProviderOptionalString(input, "callbackUrl"); callback != "" {
			parsed, err := url.Parse(callback)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "callbackUrl must be a public HTTP or HTTPS URL.")
			}
			if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "callbackUrl must target a public host.")
			}
			body["callback_url"] = parsed.String()
		}
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one request field.")
		}
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"X-API-Key": credential.APIKey, "X-API-Secret": credential.APISecret},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "Nyne.ai request failed."
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), secrets...)
	}
	object, err := providers.ProviderJSONObject(raw, "Nyne.ai")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	switch {
	case req.ActionID == "nyne_ai.get_usage":
		return nyneAINormalizeUsage(object), nil
	case nyneAIGetPaths[req.ActionID] == "/person/search" || nyneAIGetPaths[req.ActionID] == "/company/search":
		return nyneAINormalizeSearch(object), nil
	case nyneAIGetPaths[req.ActionID] != "":
		return nyneAINormalizeEnrichment(object), nil
	default:
		return nyneAINormalizeSubmit(object), nil
	}
}

func nyneAIHasAny(input map[string]any, fields []string) bool {
	for _, field := range fields {
		switch value := input[field].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return true
			}
		case nil:
		default:
			return true
		}
	}
	return false
}

func nyneAINormalizeUsage(object map[string]any) map[string]any {
	result := map[string]any{
		"month":         nyneAINullableInt(object["month"]),
		"year":          nyneAINullableInt(object["year"]),
		"period":        providers.ProviderNullableString(object["period"]),
		"creditsUsed":   map[string]any{},
		"requestsCount": map[string]any{},
		"limits":        map[string]any{},
		"breakdown":     map[string]any{},
		"raw":           object,
	}
	for key, target := range map[string]string{"credits_used": "creditsUsed", "requests_count": "requestsCount", "limits": "limits", "breakdown": "breakdown"} {
		if nested, ok := object[key].(map[string]any); ok {
			result[target] = nested
		}
	}
	return result
}

func nyneAINormalizeSubmit(object map[string]any) map[string]any {
	return map[string]any{
		"requestId": object["request_id"],
		"status":    providers.ProviderOptionalString(object, "status"),
		"completed": nyneAINullableBool(object["completed"]),
		"raw":       object,
	}
}

func nyneAINormalizeSearch(object map[string]any) map[string]any {
	result := nyneAINormalizeSubmit(object)
	items, _ := object["results"].([]any)
	objects := make([]any, 0, len(items))
	for _, item := range items {
		entry, _ := item.(map[string]any)
		if entry == nil {
			entry = map[string]any{}
		}
		objects = append(objects, entry)
	}
	result["results"] = objects
	result["returnedCount"] = nyneAINullableInt(object["returned_count"])
	result["totalResults"] = nyneAINullableInt(object["total_results"])
	result["hasMore"] = nyneAINullableBool(object["has_more"])
	result["nextCursor"] = providers.ProviderNullableString(object["next_cursor"])
	result["nextOffset"] = nyneAINullableInt(object["next_offset"])
	return result
}

func nyneAINormalizeEnrichment(object map[string]any) map[string]any {
	result := nyneAINormalizeSubmit(object)
	result["result"] = providers.ProviderNullableObject(object["result"])
	return result
}

func nyneAINullableInt(value any) any {
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return int(number)
	}
	return nil
}

func nyneAINullableBool(value any) any {
	if value == nil {
		return nil
	}
	if flag, ok := value.(bool); ok {
		return flag
	}
	return nil
}
