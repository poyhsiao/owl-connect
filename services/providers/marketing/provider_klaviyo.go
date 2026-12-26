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

const (
	klaviyoBaseURL   = "https://a.klaviyo.com"
	klaviyoRevision  = "2026-04-15"
	klaviyoAPIAccept = "application/vnd.api+json"
)

// klaviyoExecutor implements the Klaviyo JSON:API profile, campaign and event actions.
type klaviyoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKlaviyoExecutor() *klaviyoExecutor {
	return &klaviyoExecutor{client: http.DefaultClient, baseURL: klaviyoBaseURL}
}

func (e *klaviyoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Klaviyo", providers.APIKeyHeader("Authorization", "Klaviyo-API-Key "))
	if err != nil {
		return nil, err
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "klaviyo.validate_account":
		method, path = http.MethodGet, "/api/accounts/"
	case "klaviyo.list_profiles":
		method, path = http.MethodGet, "/api/profiles/"
		if err := klaviyoPagination(req.Input, query); err != nil {
			return nil, err
		}
	case "klaviyo.get_profile":
		id, err := providers.ProviderInputString(req.Input, "profileId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/profiles/"+providers.JSEncode(id)+"/"
	case "klaviyo.list_campaigns":
		method, path = http.MethodGet, "/api/campaigns/"
		if err := klaviyoPagination(req.Input, query); err != nil {
			return nil, err
		}
		channel, err := providers.ProviderInputString(req.Input, "channel")
		if err != nil {
			return nil, err
		}
		if channel != "email" && channel != "sms" && channel != "mobile_push" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "channel must be email, sms or mobile_push.")
		}
		filter := "equals(messages.channel,'" + channel + "')"
		if extra := providers.ProviderOptionalString(req.Input, "filter"); extra != "" {
			filter += "," + extra
		}
		query.Set("filter", filter)
	case "klaviyo.get_campaign":
		id, err := providers.ProviderInputString(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/campaigns/"+providers.JSEncode(id)+"/"
	case "klaviyo.list_events":
		method, path = http.MethodGet, "/api/events/"
		if err := klaviyoPagination(req.Input, query); err != nil {
			return nil, err
		}
	case "klaviyo.create_event":
		method, path = http.MethodPost, "/api/events/"
		payload, err := klaviyoCreateEventBody(req.Input)
		if err != nil {
			return nil, err
		}
		body = payload
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"Accept":        klaviyoAPIAccept,
		"Revision":      klaviyoRevision,
	}
	if body != nil {
		headers["Content-Type"] = klaviyoAPIAccept
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	var object map[string]any
	if len(strings.TrimSpace(string(raw))) > 0 {
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, klaviyoStatusError(raw, status, secret)
		}
		var ok bool
		object, ok = payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klaviyo response was not an object.")
		}
	} else {
		object = map[string]any{}
	}
	if status < 200 || status >= 300 {
		return nil, klaviyoStatusError(raw, status, secret)
	}

	switch req.ActionID {
	case "klaviyo.validate_account":
		return map[string]any{"account": klaviyoSingleResource(object), "raw": object}, nil
	case "klaviyo.get_profile", "klaviyo.get_campaign":
		key := "profile"
		if req.ActionID == "klaviyo.get_campaign" {
			key = "campaign"
		}
		return map[string]any{key: klaviyoSingleResource(object), "raw": object}, nil
	case "klaviyo.create_event":
		return map[string]any{"accepted": true}, nil
	default:
		data, _ := object["data"].([]any)
		if data == nil {
			data = []any{}
		}
		items := make([]any, 0, len(data))
		for _, item := range data {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klaviyo data item was not an object.")
			}
			items = append(items, record)
		}
		links := object["links"]
		if links == nil {
			links = map[string]any{}
		}
		meta := object["meta"]
		if meta == nil {
			meta = map[string]any{}
		}
		return map[string]any{"data": items, "links": links, "meta": meta, "raw": object}, nil
	}
}

func klaviyoPagination(input map[string]any, query url.Values) error {
	for _, field := range []string{"filter", "sort"} {
		if text := providers.ProviderOptionalString(input, field); text != "" {
			query.Set(field, text)
		}
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return err
	} else if ok {
		if pageSize < 1 || pageSize > 100 {
			return contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 100.")
		}
		query.Set("page[size]", strconv.Itoa(pageSize))
	}
	if cursor := providers.ProviderOptionalString(input, "pageCursor"); cursor != "" {
		query.Set("page[cursor]", cursor)
	}

	return nil
}

func klaviyoCreateEventBody(input map[string]any) (map[string]any, error) {
	metricName, err := providers.ProviderInputString(input, "metricName")
	if err != nil {
		return nil, err
	}
	profile, ok := input["profile"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "profile must be an object.")
	}
	profileData := map[string]any{"type": "profile"}
	if id := providers.ProviderOptionalString(profile, "id"); id != "" {
		profileData["id"] = id
	}
	profileAttributes := map[string]any{}
	for inputKey, outputKey := range map[string]string{
		"email": "email", "phoneNumber": "phone_number", "externalId": "external_id", "anonymousId": "anonymous_id",
	} {
		if text := providers.ProviderOptionalString(profile, inputKey); text != "" {
			profileAttributes[outputKey] = text
		}
	}
	if len(profileAttributes) > 0 {
		profileData["attributes"] = profileAttributes
	}
	if profileData["id"] == nil && len(profileAttributes) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "profile must include id, email, phoneNumber, externalId or anonymousId.")
	}

	attributes := map[string]any{
		"properties": map[string]any{},
		"metric": map[string]any{
			"data": map[string]any{
				"type":       "metric",
				"attributes": map[string]any{"name": metricName},
			},
		},
		"profile": map[string]any{"data": profileData},
	}
	if properties, ok := input["properties"].(map[string]any); ok {
		attributes["properties"] = properties
	}
	for inputKey, outputKey := range map[string]string{"time": "time", "uniqueId": "unique_id"} {
		if value := input[inputKey]; value != nil {
			attributes[outputKey] = value
		}
	}
	if value := input["value"]; value != nil {
		attributes["value"] = value
	}

	return map[string]any{"data": map[string]any{"type": "event", "attributes": attributes}}, nil
}

func klaviyoSingleResource(object map[string]any) any {
	if data, ok := object["data"].(map[string]any); ok {
		return data
	}

	return nil
}

func klaviyoStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			if errors, ok := object["errors"].([]any); ok {
				parts := make([]string, 0, len(errors))
				for _, item := range errors {
					if record, ok := item.(map[string]any); ok {
						for _, field := range []string{"detail", "title"} {
							if text, _ := record[field].(string); text != "" {
								parts = append(parts, text)
								break
							}
						}
					}
				}
				message = strings.Join(parts, "; ")
			}
		}
	}
	if message == "" {
		message = "Klaviyo request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
