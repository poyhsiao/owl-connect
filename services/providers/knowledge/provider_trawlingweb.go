package knowledge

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

const trawlingwebBaseURL = "https://api.trawlingweb.com"

type trawlingwebExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTrawlingwebExecutor() *trawlingwebExecutor {
	return &trawlingwebExecutor{client: http.DefaultClient, baseURL: trawlingwebBaseURL}
}

func (e *trawlingwebExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "trawlingweb.search_news" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "TrawlingWeb", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	search, err := providers.ProviderInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}
	countryPreference, err := providers.ProviderInputString(req.Input, "countryPreference")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	query.Set("q", search)
	query.Set("country_pref", strings.ToLower(countryPreference))
	for _, field := range []string{"fromTimestamp", "toTimestamp", "size"} {
		if value, ok, err := providers.ProviderOptionalInt(req.Input, field); err != nil {
			return nil, err
		} else if ok {
			query.Set(map[string]string{"fromTimestamp": "ts", "toTimestamp": "tsi", "size": "size"}[field], strconv.Itoa(value))
		}
	}
	for _, field := range []string{"sortBy", "order"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, field)); value != "" {
			query.Set(map[string]string{"sortBy": "sort", "order": "order"}[field], value)
		}
	}
	query.Set("format", "json")

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TrawlingWeb returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := trawlingwebErrorMessage(payload, status)
		message = providers.ProviderRedactKey(message, auth.QueryValue)
		switch {
		case status == http.StatusTooManyRequests:
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	payloadObject, _ := payload.(map[string]any)
	response, ok := payloadObject["response"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TrawlingWeb response did not include response.data.")
	}
	data, ok := response["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TrawlingWeb response did not include response.data.")
	}
	result := map[string]any{"data": data}
	for _, field := range []string{"requestLeft", "totalResults", "restResults"} {
		if value, ok := trawlingwebNonNegativeInteger(response[field]); ok {
			result[field] = value
		}
	}
	if next, ok := response["next"].(string); ok {
		if cursor := trawlingwebNextCursor(next); cursor != nil {
			result["nextCursor"] = cursor
		}
	}

	return result, nil
}

func trawlingwebErrorMessage(payload any, status int) string {
	body, _ := payload.(map[string]any)
	nested, _ := body["response"].(map[string]any)
	for _, candidate := range []any{body["message"], body["error"], nested["message"], nested["error"]} {
		if text, ok := candidate.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return "TrawlingWeb request failed with HTTP " + strconv.Itoa(status)
}

func trawlingwebNextCursor(next string) map[string]any {
	parsed, err := url.Parse(next)
	if err != nil {
		return nil
	}
	cursor := map[string]any{}
	if value, ok := trawlingwebNonNegativeInteger(parsed.Query().Get("ts")); ok {
		cursor["fromTimestamp"] = value
	}
	if value, ok := trawlingwebNonNegativeInteger(parsed.Query().Get("tsi")); ok {
		cursor["toTimestamp"] = value
	}
	if len(cursor) == 0 {
		return nil
	}

	return cursor
}

func trawlingwebNonNegativeInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed >= 0 && typed == float64(int64(typed)) {
			return int(typed), true
		}
	case int:
		if typed >= 0 {
			return typed, true
		}
	case string:
		if strings.TrimSpace(typed) == "" {
			return 0, false
		}
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil && parsed >= 0 {
			return parsed, true
		}
	}

	return 0, false
}
