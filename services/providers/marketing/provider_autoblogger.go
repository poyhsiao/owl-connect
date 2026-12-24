package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const autobloggerBaseURL = "https://dash.autoblogging.ai/api/v1"

// autobloggerExecutor implements the Autoblogging.ai article generation
// actions. Every request posts to /articles with the API key and dashboard
// email in the JSON body.
type autobloggerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAutobloggerExecutor() *autobloggerExecutor {
	return &autobloggerExecutor{client: http.DefaultClient, baseURL: autobloggerBaseURL}
}

type autobloggerCredential struct {
	APIKey         string `json:"apiKey"`
	DashboardEmail string `json:"dashboardEmail"`
}

func (e *autobloggerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if _, _, err := providers.ResolveAPIKeySecret(req.Credentials, "Autoblogging.ai", providers.APIKeyJSONBody("api_key")); err != nil {
		return nil, err
	}
	var credential autobloggerCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Autoblogging.ai Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	dashboardEmail := strings.TrimSpace(credential.DashboardEmail)
	if dashboardEmail == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "dashboardEmail is required.")
	}

	switch req.ActionID {
	case "autoblogger.create_article":
		return e.createArticle(ctx, req.Input, apiKey, dashboardEmail)
	case "autoblogger.fetch_article":
		return e.fetchArticle(ctx, req.Input, apiKey, dashboardEmail)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *autobloggerExecutor) createArticle(ctx context.Context, input map[string]any, apiKey, dashboardEmail string) (any, error) {
	title, err := providers.ProviderInputString(input, "title")
	if err != nil {
		return nil, err
	}

	body := map[string]any{
		"dashboard_email":         dashboardEmail,
		"api_key":                 apiKey,
		"request_type":            "create_article",
		"title":                   title,
		"language":                autobloggerString(input, "language", "English"),
		"length":                  autobloggerString(input, "length", "medium"),
		"tone_of_voice":           autobloggerString(input, "tone_of_voice", "third-person"),
		"writing_style":           autobloggerString(input, "writing_style", "professional"),
		"type_of_article":         autobloggerString(input, "type_of_article", "informative"),
		"faqs":                    autobloggerString(input, "faqs", "yes"),
		"imagegeneration":         autobloggerString(input, "imagegeneration", "no"),
		"godlikemode":             autobloggerString(input, "godlikemode", "no"),
		"serp_location":           autobloggerString(input, "serp_location", "us"),
		"outlinefromcompetition":  autobloggerString(input, "outlinefromcompetition", "yes"),
		"keytakeaways":            autobloggerString(input, "keytakeaways", "yes"),
		"externallinks":           autobloggerString(input, "externallinks", "yes"),
		"videoembed":              autobloggerString(input, "videoembed", "no"),
		"source_context":          autobloggerString(input, "source_context", "na"),
		"wordpresspush":           autobloggerString(input, "wordpresspush", "no"),
		"wp_siteurl":              autobloggerString(input, "wp_siteurl", ""),
		"wp_username":             autobloggerString(input, "wp_username", ""),
		"wp_password":             autobloggerString(input, "wp_password", ""),
		"wp_category":             autobloggerString(input, "wp_category", ""),
		"wp_status":               autobloggerString(input, "wp_status", "draft"),
		"wp_customtext":           autobloggerString(input, "wp_customtext", "na"),
		"applyautogenerateslugs":  autobloggerString(input, "applyautogenerateslugs", "no"),
		"applyautogeneratetitles": autobloggerString(input, "applyautogeneratetitles", "no"),
		"combotpush":              autobloggerString(input, "combotpush", "no"),
		"combot_triggerid":        autobloggerString(input, "combot_triggerid", "na"),
		"intense_optimize":        autobloggerString(input, "intense_optimize", "no"),
		"ai_proofreader":          autobloggerString(input, "ai_proofreader", "no"),
		"proofreading_guidelines": autobloggerString(input, "proofreading_guidelines", "na"),
		"infographics":            autobloggerString(input, "infographics", "no"),
	}
	if projectName := providers.ProviderOptionalString(input, "project_name"); projectName != "" {
		body["project_name"] = projectName
	}

	payload, err := e.request(ctx, body, apiKey, dashboardEmail)
	if err != nil {
		return nil, err
	}
	record, _ := payload.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	status, _ := record["status"].(string)
	if status == "" {
		status = "success"
	}
	articleID, ok := record["article_id"].(string)
	if !ok || articleID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "autoblogger response missing article_id")
	}
	result := map[string]any{"status": status, "article_id": articleID}
	if creditsUsed, ok := autobloggerNumber(record["credits_used"]); ok {
		result["credits_used"] = creditsUsed
	}
	if creditsRemaining, ok := autobloggerNumber(record["credits_remaining"]); ok {
		result["credits_remaining"] = creditsRemaining
	}

	return result, nil
}

func (e *autobloggerExecutor) fetchArticle(ctx context.Context, input map[string]any, apiKey, dashboardEmail string) (any, error) {
	urlToken, err := providers.ProviderInputString(input, "url_token")
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, map[string]any{
		"dashboard_email": dashboardEmail,
		"api_key":         apiKey,
		"request_type":    "fetch_article",
		"url_token":       urlToken,
	}, apiKey, dashboardEmail)
	if err != nil {
		return nil, err
	}
	record, _ := payload.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	status, ok := record["status"].(string)
	if !ok || status == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "autoblogger response missing status")
	}
	if status != "pending" && status != "completed" && status != "failed" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "unexpected autoblogger article status: %s", status)
	}
	result := map[string]any{"status": status}
	for _, field := range []string{"message", "final_title", "final_article", "error_message"} {
		if value, ok := record[field].(string); ok && value != "" {
			result[field] = value
		}
	}

	return result, nil
}

func (e *autobloggerExecutor) request(ctx context.Context, body map[string]any, apiKey, dashboardEmail string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/articles",
		Body:    body,
		Headers: map[string]string{"content-type": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), dashboardEmail)
	}

	var payload any
	if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status == http.StatusTooManyRequests {
				return nil, providers.ProviderStatusError(http.StatusTooManyRequests, "autoblogger returned invalid JSON")
			}
			return nil, contract.Errorf(contract.ErrProviderRequest, "autoblogger returned invalid JSON.")
		}
		payload = autobloggerRedactPayload(payload, apiKey, dashboardEmail)
	}

	if status < 200 || status >= 300 {
		return nil, autobloggerStatusError(status, autobloggerErrorMessage(payload))
	}

	return payload, nil
}

func autobloggerRedactPayload(value any, apiKey, dashboardEmail string) any {
	switch typed := value.(type) {
	case string:
		return providers.ProviderRedactKey(providers.ProviderRedactKey(typed, apiKey), dashboardEmail)
	case map[string]any:
		for key, item := range typed {
			typed[key] = autobloggerRedactPayload(item, apiKey, dashboardEmail)
		}
	case []any:
		for index, item := range typed {
			typed[index] = autobloggerRedactPayload(item, apiKey, dashboardEmail)
		}
	}

	return value
}

func autobloggerString(input map[string]any, name, fallback string) string {
	if value, ok := input[name].(string); ok {
		return value
	}

	return fallback
}

func autobloggerNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case int:
		return float64(number), true
	default:
		return 0, false
	}
}

func autobloggerStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "autoblogger request failed with " + http.StatusText(status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || autobloggerLooksLikeAuthError(message):
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	case status >= 400 && status < 500:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func autobloggerLooksLikeAuthError(message string) bool {
	lower := strings.ToLower(message)

	return strings.Contains(lower, "invalid api key") || strings.Contains(lower, "invalid email")
}

func autobloggerErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"error", "error_message", "message"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}
