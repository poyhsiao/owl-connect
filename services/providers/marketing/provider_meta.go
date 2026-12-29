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

const metaGraphAPIBaseURL = "https://graph.facebook.com/v25.0"

type metaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMetaExecutor() *metaExecutor {
	return &metaExecutor{client: http.DefaultClient, baseURL: metaGraphAPIBaseURL}
}

func (e *metaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "meta.get_current_user", "meta.list_ad_accounts", "meta.list_campaigns", "meta.get_insights":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Meta", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "meta.get_current_user":
		path = "/me"
		query.Set("fields", "id,name")
	case "meta.list_ad_accounts":
		path = "/me/adaccounts"
		query.Set("fields", metaNormalizeFields(req.Input["fields"], "id,account_id,name,currency,timezone_name,account_status,business_name"))
		metaAddCommonQuery(query, req.Input)
	case "meta.list_campaigns":
		adAccountID, err := providers.ProviderInputString(req.Input, "adAccountId")
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(adAccountID, "act_") {
			adAccountID = "act_" + adAccountID
		}
		path = "/" + providers.JSEncode(adAccountID) + "/campaigns"
		query.Set("fields", metaNormalizeFields(req.Input["fields"], "id,name,status,effective_status,objective,buying_type,created_time,updated_time"))
		metaAddCommonQuery(query, req.Input)
		if value, ok := req.Input["effectiveStatus"].([]any); ok {
			query.Set("effective_status", metaJSONString(value))
		}
		if value, ok := req.Input["configuredStatus"].([]any); ok {
			query.Set("configured_status", metaJSONString(value))
		}
	default:
		objectID, err := providers.ProviderInputString(req.Input, "objectId")
		if err != nil {
			return nil, err
		}
		path = "/" + providers.JSEncode(objectID) + "/insights"
		query.Set("fields", metaNormalizeFields(req.Input["fields"],
			"campaign_id,campaign_name,adset_id,adset_name,ad_id,ad_name,impressions,clicks,spend,date_start,date_stop"))
		metaAddCommonQuery(query, req.Input)
		for inputName, queryName := range map[string]string{
			"level": "level", "datePreset": "date_preset", "breakdowns": "breakdowns",
			"sort": "sort", "actionAttributionWindows": "action_attribution_windows",
		} {
			if text := metaListString(req.Input[inputName]); text != "" {
				query.Set(queryName, text)
			}
		}
		if timeRange, ok := req.Input["timeRange"].(map[string]any); ok {
			query.Set("time_range", metaJSONString(timeRange))
		}
		if filtering, ok := req.Input["filtering"].([]any); ok {
			query.Set("filtering", metaJSONString(filtering))
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		object = map[string]any{}
	}
	if status < 200 || status >= 300 || metaErrorCode(object) == 190 || metaErrorCode(object) == 4 ||
		metaErrorCode(object) == 17 || metaErrorCode(object) == 32 || metaErrorCode(object) == 613 {
		message := metaErrorMessage(object)
		if message == "" {
			message = "Meta request failed."
		}
		if metaErrorCode(object) == 4 || metaErrorCode(object) == 17 ||
			metaErrorCode(object) == 32 || metaErrorCode(object) == 613 || status == http.StatusTooManyRequests {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusTooManyRequests, message), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	switch req.ActionID {
	case "meta.get_current_user":
		id, _ := object["id"].(string)
		name := metaNullableString(object["name"])
		return map[string]any{"user": map[string]any{"id": id, "name": name, "raw": object}}, nil
	case "meta.list_ad_accounts":
		items, err := metaNormalizeList(object, "Meta ad account", func(item map[string]any) (map[string]any, error) {
			id, err := metaRequiredID(item, "id", "Meta ad account")
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"id":            id,
				"accountId":     metaNullableString(item["account_id"]),
				"name":          metaNullableString(item["name"]),
				"currency":      metaNullableString(item["currency"]),
				"timezoneName":  metaNullableString(item["timezone_name"]),
				"accountStatus": item["account_status"],
				"businessName":  metaNullableString(item["business_name"]),
				"raw":           item,
			}, nil
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"adAccounts": items, "paging": metaPaging(object["paging"])}, nil
	case "meta.list_campaigns":
		items, err := metaNormalizeList(object, "Meta campaign", func(item map[string]any) (map[string]any, error) {
			id, err := metaRequiredID(item, "id", "Meta campaign")
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"id":              id,
				"name":            metaNullableString(item["name"]),
				"status":          metaNullableString(item["status"]),
				"effectiveStatus": metaNullableString(item["effective_status"]),
				"objective":       metaNullableString(item["objective"]),
				"buyingType":      metaNullableString(item["buying_type"]),
				"createdTime":     metaNullableString(item["created_time"]),
				"updatedTime":     metaNullableString(item["updated_time"]),
				"raw":             item,
			}, nil
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"campaigns": items, "paging": metaPaging(object["paging"])}, nil
	default:
		items := []any{}
		for _, item := range metaDataArray(object) {
			items = append(items, map[string]any{
				"campaignId":   metaNullableString(item["campaign_id"]),
				"campaignName": metaNullableString(item["campaign_name"]),
				"adsetId":      metaNullableString(item["adset_id"]),
				"adsetName":    metaNullableString(item["adset_name"]),
				"adId":         metaNullableString(item["ad_id"]),
				"adName":       metaNullableString(item["ad_name"]),
				"impressions":  metaNullableString(item["impressions"]),
				"clicks":       metaNullableString(item["clicks"]),
				"spend":        metaNullableString(item["spend"]),
				"dateStart":    metaNullableString(item["date_start"]),
				"dateStop":     metaNullableString(item["date_stop"]),
				"raw":          item,
			})
		}
		return map[string]any{"insights": items, "paging": metaPaging(object["paging"])}, nil
	}
}

func metaAddCommonQuery(query url.Values, input map[string]any) {
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	for _, field := range []string{"after", "before"} {
		if text := providers.ProviderOptionalString(input, field); text != "" {
			query.Set(field, text)
		}
	}
}

func metaNormalizeFields(value any, defaultValue string) string {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return typed
		}
	case []any:
		fields := []string{}
		for _, item := range typed {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				fields = append(fields, strings.TrimSpace(text))
			}
		}
		if len(fields) > 0 {
			return strings.Join(fields, ",")
		}
	}
	return defaultValue
}

func metaListString(value any) string {
	items, ok := value.([]any)
	if !ok {
		if text, ok := value.(string); ok {
			return text
		}
		return ""
	}
	out := []string{}
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}
	return strings.Join(out, ",")
}

func metaJSONString(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

func metaNormalizeList(payload map[string]any, label string, normalize func(map[string]any) (map[string]any, error)) ([]any, error) {
	items := []any{}
	for _, item := range metaDataArray(payload) {
		value, err := normalize(item)
		if err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, nil
}

func metaDataArray(payload map[string]any) []map[string]any {
	items, _ := payload["data"].([]any)
	out := []map[string]any{}
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

func metaPaging(value any) map[string]any {
	object, _ := value.(map[string]any)
	cursors, _ := object["cursors"].(map[string]any)
	return map[string]any{
		"cursors": map[string]any{
			"before": metaNullableString(cursors["before"]),
			"after":  metaNullableString(cursors["after"]),
		},
		"next":     metaNullableString(object["next"]),
		"previous": metaNullableString(object["previous"]),
	}
}

func metaNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	return nil
}

func metaRequiredID(object map[string]any, field, label string) (string, error) {
	text, ok := object[field].(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s %s is missing.", label, field)
	}
	return text, nil
}

func metaErrorCode(payload map[string]any) float64 {
	errorObject, _ := payload["error"].(map[string]any)
	code, _ := errorObject["code"].(float64)
	return code
}

func metaErrorMessage(payload map[string]any) string {
	errorObject, _ := payload["error"].(map[string]any)
	if text, ok := errorObject["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	return ""
}
