package comms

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

const (
	ringoverEUBaseURL = "https://public-api.ringover.com/v2"
	ringoverUSBaseURL = "https://public-api-us.ringover.com/v2"
)

type ringoverExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRingoverExecutor() *ringoverExecutor {
	return &ringoverExecutor{client: http.DefaultClient, baseURL: ringoverEUBaseURL}
}

type ringoverRoute struct {
	path    string
	pathKey string
	listKey string
	query   []string
	object  bool
}

var ringoverRoutes = map[string]ringoverRoute{
	"ringover.get_team":     {path: "/teams", object: true},
	"ringover.list_groups":  {path: "/groups", listKey: "groups", query: []string{"limit_count", "limit_offset"}},
	"ringover.get_group":    {path: "/groups/", pathKey: "groupId", object: true, query: []string{"limit_count", "limit_offset"}},
	"ringover.list_users":   {path: "/users", listKey: "users"},
	"ringover.get_user":     {path: "/users/", pathKey: "userId", object: true},
	"ringover.list_numbers": {path: "/numbers", listKey: "numbers"},
	"ringover.get_number":   {path: "/numbers/", pathKey: "number", object: true},
	"ringover.list_ivrs":    {path: "/ivrs", listKey: "ivrs"},
	"ringover.get_ivr":      {path: "/ivrs/", pathKey: "ivrId", object: true},
	"ringover.list_tags":    {path: "/tags", listKey: "tags"},
	"ringover.get_tag":      {path: "/tags/", pathKey: "tagId", object: true},
	"ringover.list_calls":   {path: "/calls", listKey: "calls"},
	"ringover.get_call":     {path: "/calls/", pathKey: "callId", listKey: "calls"},
}

func (e *ringoverExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := ringoverRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey string `json:"apiKey"`
		Region string `json:"region"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Ringover Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	region := strings.ToLower(strings.TrimSpace(credential.Region))
	if region == "" {
		region = "eu"
	}
	if region != "eu" && region != "us" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "region must be eu or us.")
	}
	baseURL := e.baseURL
	if strings.Contains(baseURL, "ringover.com") {
		if region == "us" {
			baseURL = ringoverUSBaseURL
		} else {
			baseURL = ringoverEUBaseURL
		}
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.pathKey != "" {
		id, err := providers.ProviderInputString(input, route.pathKey)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, ok := input[key]; ok && value != nil {
			if integer, ok := providers.ProviderInteger(value); ok {
				query.Set(key, strconv.Itoa(integer))
			} else {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
	}
	if value, ok := input["type"]; ok && value != nil && req.ActionID == "ringover.list_numbers" {
		query.Set("type", providers.ProviderQueryString(value))
	}
	for key, from := range map[string]string{
		"start_date": "startDate", "end_date": "endDate", "last_id_returned": "lastIdReturned", "call_type": "callType",
	} {
		if value, ok := input[from]; ok && value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	for key, from := range map[string]string{"limit_count": "limitCount", "limit_offset": "limitOffset"} {
		if value, ok, err := providers.ProviderOptionalInt(input, from); err != nil {
			return nil, err
		} else if ok {
			query.Set(key, strconv.Itoa(value))
		}
	}
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: map[string]string{"Authorization": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Ringover")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(ringoverStatusError(status, payload), secret)
	}
	if route.object {
		return map[string]any{ringoverObjectKey(route.path): payload, "raw": payload}, nil
	}
	items, ok := payload[route.listKey].([]any)
	if !ok {
		if nested, ok := payload["list"].([]any); ok {
			items = nested
		} else if nested, ok := payload["call_list"].([]any); ok {
			items = nested
		} else if array, ok := any(payload).([]any); ok {
			items = array
		}
	}
	if items == nil {
		items = []any{}
	}

	return map[string]any{route.listKey: items, "raw": payload}, nil
}

func ringoverObjectKey(path string) string {
	switch {
	case strings.HasPrefix(path, "/teams"):
		return "team"
	case strings.HasPrefix(path, "/groups"):
		return "group"
	case strings.HasPrefix(path, "/users"):
		return "user"
	case strings.HasPrefix(path, "/numbers"):
		return "number"
	case strings.HasPrefix(path, "/ivrs"):
		return "ivr"
	default:
		return "tag"
	}
}

func ringoverStatusError(status int, payload any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "Ringover request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
