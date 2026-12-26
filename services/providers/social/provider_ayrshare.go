package social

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

const ayrshareBaseURL = "https://api.ayrshare.com/api"

// ayrshareExecutor implements the Ayrshare social publishing and analytics
// actions.
type ayrshareExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAyrshareExecutor() *ayrshareExecutor {
	return &ayrshareExecutor{client: http.DefaultClient, baseURL: ayrshareBaseURL}
}

type ayrshareCredential struct {
	APIKey     string `json:"apiKey"`
	ProfileKey string `json:"profileKey"`
}

func (e *ayrshareExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Ayrshare", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	profileKey := ""
	var credential ayrshareCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err == nil {
		profileKey = strings.TrimSpace(credential.ProfileKey)
	}

	switch req.ActionID {
	case "ayrshare.get_user_profile":
		return e.getUserProfile(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.list_post_history":
		return e.listPostHistory(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.publish_post":
		return e.publishPost(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.get_post":
		return e.getPost(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.delete_post":
		return e.deletePost(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.update_post":
		return e.updatePost(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.retry_post":
		return e.retryPost(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.check_post_length":
		return e.checkPostLength(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.validate_post":
		return e.validatePost(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.verify_media_url":
		return e.verifyMediaURL(ctx, req.Input, auth, secret, profileKey)
	case "ayrshare.get_post_analytics":
		return e.getPostAnalytics(ctx, req.Input, auth, secret, profileKey)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *ayrshareExecutor) getUserProfile(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	query := url.Values{}
	if value, ok := input["instagramDetails"].(bool); ok {
		query.Set("instagramDetails", strconv.FormatBool(value))
	}
	payload, err := e.request(ctx, http.MethodGet, "/user", query, nil, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "user profile response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"activeSocialAccounts": ayrshareStringArray(object["activeSocialAccounts"]),
		"displayNames":         ayrshareObjectArray(object["displayNames"]),
		"raw":                  object,
	}, nil
}

func (e *ayrshareExecutor) listPostHistory(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	query := url.Values{}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if platforms := ayrshareOptionalStringArray(input["platforms"]); platforms != nil {
		query.Set("platforms", strings.Join(platforms, ","))
	}
	for _, field := range []string{"startDate", "endDate", "status", "type", "autoRepostId"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			query.Set(field, value)
		}
	}
	if lastDays, ok, err := providers.ProviderOptionalInt(input, "lastDays"); err != nil {
		return nil, err
	} else if ok {
		query.Set("lastDays", strconv.Itoa(lastDays))
	}
	payload, err := e.request(ctx, http.MethodGet, "/history", query, nil, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "post history response")
	if err != nil {
		return nil, err
	}
	history := object["history"]
	if history == nil {
		history = object["posts"]
	}

	return map[string]any{
		"posts": ayrshareObjectArray(history),
		"raw":   object,
	}, nil
}

func (e *ayrshareExecutor) publishPost(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	body := map[string]any{
		"post":      providers.ProviderOptionalString(input, "post"),
		"platforms": ayrshareStringArray(input["platforms"]),
	}
	if mediaURLs := ayrshareOptionalStringArray(input["mediaUrls"]); mediaURLs != nil {
		body["mediaUrls"] = mediaURLs
	}
	ayrshareSetOptionalBool(body, input, "isVideo")
	ayrshareSetOptionalString(body, input, "scheduleDate")
	ayrshareSetOptionalBool(body, input, "validateScheduled")
	ayrshareSetOptionalString(body, input, "idempotencyKey")
	ayrshareSetOptionalString(body, input, "notes")

	payload, err := e.request(ctx, http.MethodPost, "/post", nil, body, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "publish post response")
	if err != nil {
		return nil, err
	}

	return ayrshareNormalizePostResult(object), nil
}

func (e *ayrshareExecutor) getPost(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodGet, "/post/"+url.PathEscape(id), nil, nil, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "get post response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"post": ayrshareNormalizePostResult(object)}, nil
}

func (e *ayrshareExecutor) deletePost(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	body := map[string]any{}
	if value := providers.ProviderOptionalString(input, "id"); value != "" {
		body["id"] = value
	}
	if bulk := ayrshareOptionalStringArray(input["bulk"]); bulk != nil {
		body["bulk"] = bulk
	}
	if value, ok := input["deleteAllScheduled"].(bool); ok {
		body["deleteAllScheduled"] = value
	}
	if value, ok := input["markManualDeleted"].(bool); ok {
		body["markManualDeleted"] = value
	}
	deleteAllScheduled, _ := body["deleteAllScheduled"].(bool)
	bulk, _ := body["bulk"].([]string)
	if !deleteAllScheduled && body["id"] == nil && len(bulk) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "delete_post requires id, bulk, or deleteAllScheduled")
	}

	payload, err := e.request(ctx, http.MethodDelete, "/post", nil, body, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "delete post response")
	if err != nil {
		return nil, err
	}
	results := object["postIds"]
	if results == nil {
		results = object["results"]
	}

	return map[string]any{
		"status":  providers.ProviderOptionalString(object, "status"),
		"id":      ayrshareNullableString(object["id"]),
		"results": ayrshareObjectArray(results),
		"errors":  ayrshareObjectArray(object["errors"]),
		"raw":     object,
	}, nil
}

func (e *ayrshareExecutor) updatePost(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"id": id}
	ayrshareSetOptionalBool(body, input, "approved")
	ayrshareSetOptionalBool(body, input, "disableComments")
	ayrshareSetOptionalString(body, input, "notes")
	ayrshareSetOptionalString(body, input, "scheduleDate")
	ayrshareSetOptionalBool(body, input, "scheduledPause")
	if youTube := ayrshareYouTubeOptions(input["youTubeOptions"]); youTube != nil {
		body["youTubeOptions"] = youTube
	}
	if len(body) == 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "update_post requires at least one update field")
	}

	payload, err := e.request(ctx, http.MethodPatch, "/post", nil, body, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "update post response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"status": providers.ProviderOptionalString(object, "status"),
		"id":     ayrshareNullableString(object["id"]),
		"raw":    object,
	}, nil
}

func (e *ayrshareExecutor) retryPost(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodPut, "/post/retry", nil, map[string]any{"id": id}, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "retry post response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"status": providers.ProviderOptionalString(object, "status"),
		"id":     ayrshareNullableString(object["id"]),
		"raw":    object,
	}, nil
}

func (e *ayrshareExecutor) checkPostLength(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	payload, err := e.request(ctx, http.MethodPost, "/post/checkPostWeight", nil, map[string]any{"post": providers.ProviderOptionalString(input, "post")}, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "post length response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"maxCharLimits":            ayrshareNumberRecord(object["maxCharLimits"]),
		"validByPlatform":          ayrshareSuffixBooleans(object, "Valid"),
		"weightedLengthByPlatform": ayrshareSuffixNumbers(object, "WeightedLength"),
		"raw":                      object,
	}, nil
}

func (e *ayrshareExecutor) validatePost(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	body := map[string]any{
		"post":      providers.ProviderOptionalString(input, "post"),
		"platforms": ayrshareStringArray(input["platforms"]),
	}
	if mediaURLs := ayrshareOptionalStringArray(input["mediaUrls"]); mediaURLs != nil {
		body["mediaUrls"] = mediaURLs
	}
	if value, ok := input["isVideo"].(bool); ok {
		body["isVideo"] = value
	}
	payload, err := e.request(ctx, http.MethodPost, "/validate/post", nil, body, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "validate post response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"status": providers.ProviderOptionalString(object, "status"),
		"valid":  ayrshareSuccessfulStatus(object),
		"errors": ayrshareObjectArray(object["errors"]),
		"raw":    object,
	}, nil
}

func (e *ayrshareExecutor) verifyMediaURL(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	mediaURL, err := providers.ProviderInputString(input, "mediaUrl")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, http.MethodPost, "/media/urlExists", nil, map[string]any{"mediaUrl": mediaURL}, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "media URL verification response")
	if err != nil {
		return nil, err
	}
	statusCode, hasStatusCode := ayrshareInt(object["statusCode"])

	return map[string]any{
		"status":      providers.ProviderOptionalString(object, "status"),
		"statusCode":  ayrshareNullableInt(statusCode, hasStatusCode),
		"statusText":  ayrshareNullableString(object["statusText"]),
		"contentType": ayrshareNullableString(object["contentType"]),
		"exists":      ayrshareSuccessfulStatus(object) && (!hasStatusCode || statusCode < 400),
		"raw":         object,
	}, nil
}

func (e *ayrshareExecutor) getPostAnalytics(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"id": id}
	if platforms := ayrshareOptionalStringArray(input["platforms"]); platforms != nil {
		body["platforms"] = platforms
	}
	payload, err := e.request(ctx, http.MethodPost, "/analytics/post", nil, body, auth, secret, profileKey)
	if err != nil {
		return nil, err
	}
	object, err := ayrshareObject(payload, "post analytics response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"status":  providers.ProviderOptionalString(object, "status"),
		"id":      ayrshareNullableString(object["id"]),
		"postIds": ayrshareObjectArray(object["postIds"]),
		"errors":  ayrshareObjectArray(object["errors"]),
		"raw":     object,
	}, nil
}

func (e *ayrshareExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, auth providers.APIKeyAuth, secret, profileKey string) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
	}
	if profileKey != "" {
		headers["profile-key"] = profileKey
	}
	var callBody any
	if body != nil {
		headers["content-type"] = "application/json"
		callBody = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    callBody,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), profileKey)
	}

	payload := any(nil)
	if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = string(raw)
		}
	}
	if status < 200 || status >= 300 {
		message := ayrshareErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		message = providers.ProviderRedactKey(message, secret)
		message = providers.ProviderRedactKey(message, profileKey)
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderStatusError(status, message)
		}
		if status >= 400 && status < 500 && status != http.StatusUnauthorized && status != http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func ayrshareObject(payload any, label string) (map[string]any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Ayrshare %s", label)
	}

	return object, nil
}

func ayrshareErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	var nested any
	if errorObject, ok := object["error"].(map[string]any); ok {
		nested = errorObject["message"]
	}

	for _, value := range []any{object["message"], object["error"], nested, object["details"]} {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func ayrshareObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			result = append(result, object)
		} else {
			result = append(result, map[string]any{})
		}
	}

	return result
}

func ayrshareStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		if texts, ok := value.([]string); ok {
			return texts
		}

		return []string{}
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}

	return result
}

func ayrshareOptionalStringArray(value any) []string {
	switch value.(type) {
	case []any, []string:
		return ayrshareStringArray(value)
	default:
		return nil
	}
}

func ayrshareNumberRecord(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	result := map[string]any{}
	for key, child := range object {
		if number, ok := child.(float64); ok {
			result[key] = number
		}
	}

	return result
}

func ayrshareNormalizePostResult(object map[string]any) map[string]any {
	return map[string]any{
		"status":  providers.ProviderOptionalString(object, "status"),
		"id":      ayrshareNullableString(object["id"]),
		"postIds": ayrshareObjectArray(object["postIds"]),
		"errors":  ayrshareObjectArray(object["errors"]),
		"raw":     object,
	}
}

func ayrshareSuccessfulStatus(object map[string]any) bool {
	return strings.ToLower(providers.ProviderOptionalString(object, "status")) == "success"
}

func ayrshareYouTubeOptions(value any) map[string]any {
	options, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	body := map[string]any{}
	for _, field := range []string{"visibility", "title", "description"} {
		if text := providers.ProviderOptionalString(options, field); text != "" {
			body[field] = text
		}
	}
	if categoryID, ok, err := providers.ProviderOptionalInt(options, "categoryId"); err == nil && ok {
		body["categoryId"] = categoryID
	}
	if len(body) == 0 {
		return nil
	}

	return body
}

func ayrshareSuffixBooleans(object map[string]any, suffix string) map[string]any {
	result := map[string]any{}
	for key, value := range object {
		if strings.HasSuffix(key, suffix) {
			if flag, ok := value.(bool); ok {
				result[ayrshareUncapitalize(strings.TrimSuffix(key, suffix))] = flag
			}
		}
	}

	return result
}

func ayrshareSuffixNumbers(object map[string]any, suffix string) map[string]any {
	result := map[string]any{}
	for key, value := range object {
		if strings.HasSuffix(key, suffix) {
			if number, ok := value.(float64); ok {
				result[ayrshareUncapitalize(strings.TrimSuffix(key, suffix))] = number
			}
		}
	}

	return result
}

func ayrshareUncapitalize(value string) string {
	if value == "" {
		return value
	}

	return strings.ToLower(value[:1]) + value[1:]
}

func ayrshareSetOptionalString(body map[string]any, input map[string]any, field string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		body[field] = value
	}
}

func ayrshareSetOptionalBool(body map[string]any, input map[string]any, field string) {
	if value, ok := input[field].(bool); ok {
		body[field] = value
	}
}

func ayrshareNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func ayrshareInt(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		if number == float64(int(number)) {
			return int(number), true
		}
	case int:
		return number, true
	}

	return 0, false
}

func ayrshareNullableInt(value int, ok bool) any {
	if !ok {
		return nil
	}

	return value
}
