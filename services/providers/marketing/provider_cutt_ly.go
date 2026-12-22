package marketing

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	cuttlyBaseURL = "https://cutt.ly"
	cuttlyAPIPath = "/api/api.php"
)

type cuttlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCuttlyExecutor() *cuttlyExecutor {
	return &cuttlyExecutor{client: http.DefaultClient, baseURL: cuttlyBaseURL}
}

func (e *cuttlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "cutt_ly.shorten_url", "cutt_ly.get_link_analytics":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Cuttly", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	if req.ActionID == "cutt_ly.shorten_url" {
		target, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		query.Set("short", target)
		if alias := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "alias")); alias != "" {
			query.Set("name", alias)
		}
		for inputName, queryName := range map[string]string{
			"useCustomDomain": "userDomain",
			"disableTitle":    "noTitle",
			"publicStats":     "public",
		} {
			if value, ok := req.Input[inputName].(bool); ok && value {
				query.Set(queryName, "1")
			}
		}
	} else {
		shortURL, err := providers.ProviderInputString(req.Input, "shortUrl")
		if err != nil {
			return nil, err
		}
		query.Set("stats", shortURL)
		for inputName, queryName := range map[string]string{"dateFrom": "date_from", "dateTo": "date_to"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, inputName)); value != "" {
				query.Set(queryName, value)
			}
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + cuttlyAPIPath + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = string(raw)
		}
	}

	if status < 200 || status >= 300 {
		return nil, cuttlyTransportError(payload, status, auth.QueryValue)
	}
	if cuttlyAuthFalse(payload) {
		return nil, cuttlyAuthError("Invalid API key", auth.QueryValue)
	}

	object, _ := payload.(map[string]any)
	if _, wrapped := object["url"]; !wrapped {
		if _, wrapped := object["stats"]; !wrapped {
			if message := cuttlyMessage(payload, ""); message != "" {
				return nil, cuttlyMessageError(message, auth.QueryValue)
			}
		}
	}

	if req.ActionID == "cutt_ly.shorten_url" {
		return cuttlyShortenResult(payload, auth.QueryValue)
	}

	return cuttlyAnalyticsResult(payload, auth.QueryValue)
}

func cuttlyShortenResult(payload any, apiKey string) (any, error) {
	object, _ := payload.(map[string]any)
	urlPayload, ok := object["url"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cuttly returned an invalid shortening response.")
	}
	status, _ := cuttlyReadNumber(urlPayload["status"])
	switch int(status) {
	case 1:
		return nil, contract.Errorf(contract.ErrInvalidInput, "Cuttly reports that the URL has already been shortened.")
	case 2:
		return nil, contract.Errorf(contract.ErrInvalidInput, "Cuttly reports that the URL is invalid.")
	case 3:
		return nil, contract.Errorf(contract.ErrInvalidInput, "Cuttly reports that the requested alias is already taken.")
	case 4:
		return nil, cuttlyAuthError("Invalid API key", apiKey)
	case 5:
		return nil, contract.Errorf(contract.ErrInvalidInput, "Cuttly reports that the URL failed validation.")
	case 6:
		return nil, contract.Errorf(contract.ErrInvalidInput, "Cuttly reports that the URL belongs to a blocked domain.")
	case 8:
		return nil, providers.ProviderStatusError(http.StatusTooManyRequests, "Cuttly reports that the monthly shortening limit has been reached.")
	case 7:
		shortURL, err := cuttlyRequiredString(urlPayload["shortLink"], "shortLink")
		if err != nil {
			return nil, err
		}
		fullURL, err := cuttlyRequiredString(urlPayload["fullLink"], "fullLink")
		if err != nil {
			return nil, err
		}
		result := map[string]any{"shortUrl": shortURL, "url": fullURL}
		if title, ok := cuttlyOptionalString(urlPayload["title"]); ok {
			result["title"] = title
		}
		if createdAt, ok := cuttlyOptionalString(urlPayload["date"]); ok {
			result["createdAt"] = createdAt
		}

		return result, nil
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cuttly returned an unknown shortening status: %s.", cuttlyUnknownStatus(urlPayload["status"]))
	}
}

func cuttlyAnalyticsResult(payload any, apiKey string) (any, error) {
	object, _ := payload.(map[string]any)
	statsPayload, ok := object["stats"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cuttly returned an invalid analytics response.")
	}
	if status, present := cuttlyReadNumber(statsPayload["status"]); present && int(status) != 1 {
		message := cuttlyMessage(payload, "Cuttly returned an invalid analytics response")
		if int(status) == 4 {
			return nil, cuttlyAuthError(message, apiKey)
		}
		return nil, cuttlyMessageError(message, apiKey)
	}

	shortURL, err := cuttlyRequiredString(statsPayload["shortLink"], "shortLink")
	if err != nil {
		return nil, err
	}
	fullURL, err := cuttlyRequiredString(statsPayload["fullLink"], "fullLink")
	if err != nil {
		return nil, err
	}
	devices, _ := statsPayload["devices"].(map[string]any)
	botsValue := statsPayload["bots"]

	result := map[string]any{
		"shortUrl":         shortURL,
		"url":              fullURL,
		"totalClicks":      cuttlyReadCount(statsPayload["clicks"]),
		"facebookClicks":   cuttlyReadCount(statsPayload["facebook"]),
		"twitterClicks":    cuttlyReadCount(statsPayload["twitter"]),
		"linkedinClicks":   cuttlyReadCount(statsPayload["linkedin"]),
		"otherClicks":      cuttlyReadCount(statsPayload["rest"]),
		"botClicks":        cuttlyReadBotCount(botsValue),
		"referrers":        cuttlyReadReferrers(cuttlyObjectField(statsPayload["refs"], "ref")),
		"countries":        cuttlyReadTaggedBreakdown(devices["geo"]),
		"deviceTypes":      cuttlyReadTaggedBreakdown(devices["dev"]),
		"operatingSystems": cuttlyReadTaggedBreakdown(devices["sys"]),
		"browsers":         cuttlyReadTaggedBreakdown(devices["bro"]),
		"brands":           cuttlyReadTaggedBreakdown(devices["brand"]),
		"languages":        cuttlyReadTaggedBreakdown(devices["lang"]),
		"bots":             cuttlyReadBots(botsValue),
	}
	for field, key := range map[string]string{"title": "title", "createdAt": "date"} {
		if value, ok := cuttlyOptionalString(statsPayload[key]); ok {
			result[field] = value
		}
	}

	return result, nil
}

func cuttlyTransportError(payload any, status int, apiKey string) error {
	message := cuttlyMessage(payload, "Cuttly request failed with status "+strconv.Itoa(status))
	message = providers.ProviderRedactKey(message, apiKey)
	if status == http.StatusUnauthorized || status == http.StatusForbidden || cuttlyAuthFalse(payload) {
		return cuttlyAuthError(message, apiKey)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest {
		return cuttlyMessageError(message, apiKey)
	}

	return providers.ProviderStatusError(status, message)
}

func cuttlyAuthError(message, apiKey string) error {
	return providers.ProviderStatusError(http.StatusUnauthorized, providers.ProviderRedactKey(message, apiKey))
}

func cuttlyMessageError(message, apiKey string) error {
	normalized := strings.ToLower(strings.TrimSpace(message))
	message = providers.ProviderRedactKey(message, apiKey)
	switch {
	case strings.Contains(normalized, "invalid api key"), strings.Contains(normalized, "api key is incorrect"), strings.Contains(normalized, "auth:false"):
		return cuttlyAuthError(message, apiKey)
	case strings.Contains(normalized, "too many requests"),
		strings.Contains(normalized, "monthly link limit"),
		strings.Contains(normalized, "shortening limit"),
		strings.Contains(normalized, "subscription has expired"),
		strings.Contains(normalized, "insufficient subscription level"):
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case strings.Contains(normalized, "incorrect date format"),
		strings.Contains(normalized, "didn't pass the validation"),
		strings.Contains(normalized, "blocked domain"),
		strings.Contains(normalized, "already been shortened"),
		strings.Contains(normalized, "already taken"),
		strings.Contains(normalized, "not a link"),
		strings.Contains(normalized, "url does not exist"),
		strings.Contains(normalized, "do not own"):
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func cuttlyAuthFalse(payload any) bool {
	object, ok := payload.(map[string]any)
	if !ok {
		return false
	}
	value, ok := object["auth"].(bool)

	return ok && !value
}

func cuttlyMessage(payload any, fallback string) string {
	if text, ok := payload.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed
		}
		return fallback
	}
	object, _ := payload.(map[string]any)
	for _, key := range []string{"message", "error", "msg", "errorMessage"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return fallback
}

func cuttlyRequiredString(value any, fieldName string) (string, error) {
	if text, ok := cuttlyOptionalString(value); ok {
		return text, nil
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "Cuttly response is missing %s.", fieldName)
}

func cuttlyOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)

	return text, text != ""
}

func cuttlyUnknownStatus(value any) string {
	if number, ok := cuttlyReadNumber(value); ok {
		return strconv.Itoa(int(number))
	}

	return "unknown"
}

func cuttlyReadNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
			return typed, true
		}
	case string:
		if strings.TrimSpace(typed) == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
			return parsed, true
		}
	}

	return 0, false
}

func cuttlyReadCount(value any) int {
	parsed, ok := cuttlyReadNumber(value)
	if !ok {
		return 0
	}
	if parsed < 0 {
		return 0
	}

	return int(math.Trunc(parsed))
}

func cuttlyReadReferrers(value any) []any {
	entries := cuttlyObjectList(value)
	result := make([]any, 0, len(entries))
	for _, entry := range entries {
		domain := ""
		if text, ok := cuttlyOptionalString(entry["link"]); ok {
			domain = text
		} else if text, ok := cuttlyOptionalString(entry["domain"]); ok {
			domain = text
		}
		if domain == "" {
			continue
		}
		result = append(result, map[string]any{"domain": domain, "clicks": cuttlyReadCount(entry["clicks"])})
	}

	return result
}

func cuttlyReadTaggedBreakdown(value any) []any {
	entries := cuttlyObjectList(value)
	result := make([]any, 0, len(entries))
	for _, entry := range entries {
		tag, ok := cuttlyOptionalString(entry["tag"])
		if !ok {
			continue
		}
		result = append(result, map[string]any{"tag": tag, "clicks": cuttlyReadCount(entry["clicks"])})
	}

	return result
}

func cuttlyReadBots(value any) []any {
	nested := value
	if object, ok := value.(map[string]any); ok {
		if bots, exists := object["bots"]; exists {
			nested = bots
		} else if items, exists := object["items"]; exists {
			nested = items
		}
	}
	entries := cuttlyObjectList(nested)
	result := make([]any, 0, len(entries))
	for _, entry := range entries {
		name, ok := cuttlyOptionalString(entry["name"])
		if !ok {
			continue
		}
		result = append(result, map[string]any{"name": name, "clicks": cuttlyReadCount(entry["clicks"])})
	}

	return result
}

func cuttlyReadBotCount(value any) int {
	if parsed, ok := cuttlyReadNumber(value); ok {
		if parsed < 0 {
			return 0
		}
		return int(math.Trunc(parsed))
	}
	if object, ok := value.(map[string]any); ok {
		for _, key := range []string{"clicks", "total", "totalClicks"} {
			if parsed, ok := cuttlyReadNumber(object[key]); ok {
				if parsed < 0 {
					return 0
				}
				return int(math.Trunc(parsed))
			}
		}
	}
	total := 0
	for _, entry := range cuttlyReadBots(value) {
		if record, ok := entry.(map[string]any); ok {
			if clicks, ok := record["clicks"].(int); ok {
				total += clicks
			}
		}
	}

	return total
}

func cuttlyObjectList(value any) []map[string]any {
	if items, ok := value.([]any); ok {
		records := make([]map[string]any, 0, len(items))
		for _, item := range items {
			if record, ok := item.(map[string]any); ok {
				records = append(records, record)
			}
		}
		return records
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	_, hasClicks := object["clicks"]
	_, hasTag := object["tag"]
	_, hasLink := object["link"]
	_, hasDomain := object["domain"]
	_, hasName := object["name"]
	if hasClicks && (hasTag || hasLink || hasDomain || hasName) {
		return []map[string]any{object}
	}
	records := make([]map[string]any, 0, len(object))
	for _, item := range object {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
		}
	}

	return records
}

func cuttlyObjectField(value any, field string) any {
	if object, ok := value.(map[string]any); ok {
		return object[field]
	}

	return nil
}
