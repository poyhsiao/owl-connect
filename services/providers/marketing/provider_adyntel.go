package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	adyntelBaseURL        = "https://api.adyntel.com"
	adyntelRequestTimeout = 65 * time.Second
)

type adyntelCredential struct {
	Email string `json:"email"`
}

// adyntelExecutor implements the Adyntel ad library and keyword actions. The
// API key and account email travel in each JSON request body.
type adyntelExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAdyntelExecutor() *adyntelExecutor {
	return &adyntelExecutor{client: http.DefaultClient, baseURL: adyntelBaseURL}
}

func (e *adyntelExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "adyntel.search_meta_ads", "adyntel.search_google_ads", "adyntel.search_linkedin_ads",
		"adyntel.search_tiktok_ads", "adyntel.get_tiktok_ad_details", "adyntel.get_domain_keywords":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "Adyntel", providers.APIKeyJSONBody("api_key"))
	if err != nil {
		return nil, err
	}
	email, err := adyntelEmail(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "adyntel.search_meta_ads":
		if err := adyntelRequireAny(req.Input, "company_domain", "facebook_url"); err != nil {
			return nil, err
		}
		return e.adSearch(ctx, auth, email, "/facebook", adyntelPick(req.Input, []string{
			"company_domain", "facebook_url", "country_code", "continuation_token", "media_type", "active_status",
		}))
	case "adyntel.search_google_ads":
		if _, err := providers.ProviderInputString(req.Input, "company_domain"); err != nil {
			return nil, err
		}
		return e.adSearch(ctx, auth, email, "/google", adyntelPick(req.Input, []string{
			"company_domain", "media_type", "continuation_token", "extract_text", "data_provider",
		}))
	case "adyntel.search_linkedin_ads":
		if err := adyntelRequireAny(req.Input, "company_domain", "linkedin_page_id"); err != nil {
			return nil, err
		}
		return e.adSearch(ctx, auth, email, "/linkedin", adyntelPick(req.Input, []string{
			"company_domain", "linkedin_page_id", "continuation_token", "extract", "live_ads", "data_provider",
		}))
	case "adyntel.search_tiktok_ads":
		if _, err := providers.ProviderInputString(req.Input, "keyword"); err != nil {
			return nil, err
		}
		return e.adSearch(ctx, auth, email, "/tiktok_search", adyntelPick(req.Input, []string{"keyword", "country_code"}))
	case "adyntel.get_tiktok_ad_details":
		if _, err := providers.ProviderInputString(req.Input, "id"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, email, "/tiktok_ad_details", adyntelPick(req.Input, []string{"id"}))
		if err != nil {
			return nil, err
		}
		return map[string]any{"no_results": payload == nil, "raw": adyntelObjectOrNil(payload)}, nil
	default:
		if _, err := providers.ProviderInputString(req.Input, "company_domain"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, email, "/domain-keywords", adyntelPick(req.Input, []string{"company_domain", "language", "limit"}))
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)

		return map[string]any{
			"no_results":          payload == nil,
			"organic":             adyntelRecordOrNil(record["organic"]),
			"organic_percentages": adyntelRecordOrNil(record["organic_percentages"]),
			"paid":                adyntelRecordOrNil(record["paid"]),
			"paid_percentages":    adyntelRecordOrNil(record["paid_percentages"]),
			"raw":                 adyntelObjectOrNil(payload),
		}, nil
	}
}

func (e *adyntelExecutor) adSearch(ctx context.Context, auth providers.APIKeyAuth, email, path string, body map[string]any) (any, error) {
	payload, err := e.request(ctx, auth, email, path, body)
	if err != nil {
		return nil, err
	}
	record, _ := payload.(map[string]any)

	result := map[string]any{
		"no_results":         payload == nil,
		"ads":                adyntelExtractAds(record),
		"continuation_token": adyntelNullableString(record["continuation_token"]),
		"page_id":            adyntelNullableString(record["page_id"]),
		"is_last_page":       adyntelNullableBool(record["is_last_page"]),
		"number_of_ads":      adyntelNullableInt(record["number_of_ads"]),
		"total_ads":          adyntelNullableInt(record["total_ads"]),
		"total_ad_count":     adyntelNullableInt(record["total_ad_count"]),
		"raw":                adyntelObjectOrNil(payload),
	}

	return result, nil
}

func (e *adyntelExecutor) request(ctx context.Context, auth providers.APIKeyAuth, email, path string, body map[string]any) (any, error) {
	payload := make(map[string]any, len(body)+2)
	payload[auth.BodyName] = auth.BodyValue
	payload["email"] = email
	for key, value := range body {
		payload[key] = value
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    payload,
		Timeout: adyntelRequestTimeout,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.BodyValue)
	}
	if status == http.StatusNoContent {
		return nil, nil
	}

	var value any
	text := strings.TrimSpace(string(raw))
	if text != "" {
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Adyntel response: %s", err)
		}
	}
	if status < 200 || status >= 300 {
		return nil, adyntelError(status, value, auth.BodyValue)
	}

	return value, nil
}

func adyntelEmail(credentials string) (string, error) {
	var credential adyntelCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Adyntel Connection credential must be JSON with an apiKey.")
	}
	email := strings.TrimSpace(credential.Email)
	if email == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Adyntel account email is required")
	}

	return email, nil
}

func adyntelError(status int, payload any, secret string) error {
	message := adyntelErrorMessage(payload)
	if message == "" {
		message = "Adyntel request failed with status " + http.StatusText(status)
	}
	message = providers.ProviderRedactKey(message, secret)

	if status == http.StatusPaymentRequired || status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}

	return providers.ProviderStatusError(status, message)
}

func adyntelErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "detail", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func adyntelPick(input map[string]any, keys []string) map[string]any {
	body := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}

	return body
}

func adyntelRequireAny(input map[string]any, names ...string) error {
	for _, name := range names {
		if value, ok := input[name].(string); ok && strings.TrimSpace(value) != "" {
			return nil
		}
	}

	return contract.Errorf(contract.ErrInvalidInput, "One of %s is required.", strings.Join(names, ", "))
}

func adyntelExtractAds(record map[string]any) []any {
	if record == nil {
		return []any{}
	}
	for _, key := range []string{"ads", "data"} {
		if items, ok := record[key].([]any); ok {
			return adyntelObjectItems(items)
		}
	}
	results, ok := record["results"].([]any)
	if !ok {
		return []any{}
	}
	flattened := make([]any, 0, len(results))
	for _, item := range results {
		if nested, ok := item.([]any); ok {
			flattened = append(flattened, nested...)
			continue
		}
		flattened = append(flattened, item)
	}

	return adyntelObjectItems(flattened)
}

func adyntelObjectItems(items []any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func adyntelObjectOrNil(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func adyntelRecordOrNil(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func adyntelNullableString(value any) any {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return nil
	}

	return strings.TrimSpace(text)
}

func adyntelNullableBool(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func adyntelNullableInt(value any) any {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return nil
	}

	return int(number)
}
