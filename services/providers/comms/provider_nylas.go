package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const nylasDefaultBaseURL = "https://api.us.nylas.com/v3"

type nylasExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNylasExecutor() *nylasExecutor {
	return &nylasExecutor{client: http.DefaultClient}
}

var nylasActionNames = map[string]bool{
	"nylas.list_grants":    true,
	"nylas.get_grant":      true,
	"nylas.list_calendars": true,
	"nylas.list_events":    true,
}

var nylasGrantStatuses = map[string]bool{"valid": true, "invalid": true}

func (e *nylasExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nylasActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Nylas", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = nylasDefaultBaseURL
	}
	input := req.Input
	query := url.Values{}
	path := ""

	switch req.ActionID {
	case "nylas.list_grants":
		path = "/grants"
		if err := nylasQueryNumbers(input, query, map[string]string{
			"limit": "limit", "offset": "offset", "since": "since", "before": "before",
		}); err != nil {
			return nil, err
		}
		for _, pair := range [][2]string{
			{"email", "email"}, {"provider", "provider"}, {"grantStatus", "grant_status"},
			{"workspaceId", "workspace_id"}, {"orderBy", "order_by"}, {"sortBy", "sort_by"},
		} {
			if value := providers.ProviderOptionalString(input, pair[0]); value != "" {
				if pair[0] == "grantStatus" && !nylasGrantStatuses[value] {
					return nil, contract.Errorf(contract.ErrInvalidInput, "grantStatus must be valid or invalid.")
				}
				query.Set(pair[1], value)
			}
		}
	case "nylas.get_grant", "nylas.list_calendars", "nylas.list_events":
		grantID, err := providers.ProviderInputString(input, "grantId")
		if err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "nylas.get_grant":
			path = "/grants/" + providers.JSEncode(grantID)
			nylasQueryBool(input, query, "exposeAliases", "expose_aliases")
		case "nylas.list_calendars":
			path = "/grants/" + providers.JSEncode(grantID) + "/calendars"
			if err := nylasQueryNumbers(input, query, map[string]string{"limit": "limit"}); err != nil {
				return nil, err
			}
			if value := providers.ProviderOptionalString(input, "pageToken"); value != "" {
				query.Set("page_token", value)
			}
			if value := providers.ProviderOptionalString(input, "select"); value != "" {
				query.Set("select", value)
			}
		case "nylas.list_events":
			path = "/grants/" + providers.JSEncode(grantID) + "/events"
			calendarID, err := providers.ProviderInputString(input, "calendarId")
			if err != nil {
				return nil, err
			}
			query.Set("calendar_id", calendarID)
			if err := nylasQueryNumbers(input, query, map[string]string{
				"limit": "limit", "start": "start", "end": "end",
				"updatedAfter": "updated_after", "updatedBefore": "updated_before",
			}); err != nil {
				return nil, err
			}
			for _, pair := range [][2]string{
				{"pageToken", "page_token"}, {"title", "title"}, {"description", "description"},
				{"location", "location"}, {"select", "select"},
			} {
				if value := providers.ProviderOptionalString(input, pair[0]); value != "" {
					query.Set(pair[1], value)
				}
			}
			nylasQueryBool(input, query, "showCancelled", "show_cancelled")
			nylasQueryBool(input, query, "tentativeAsBusy", "tentative_as_busy")
		}
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderErrorDetail(raw, status)), secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Nylas")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	result := map[string]any{
		"requestId": providers.ProviderNullableString(object["request_id"]),
		"raw":       object,
	}
	switch req.ActionID {
	case "nylas.list_grants":
		result["grants"] = nylasArrayOrEmpty(object["data"])
		result["limit"] = providers.ProviderNullableNumber(object["limit"])
		result["offset"] = providers.ProviderNullableNumber(object["offset"])
	case "nylas.get_grant":
		if data, ok := object["data"].(map[string]any); ok {
			result["grant"] = data
		} else {
			result["grant"] = nil
		}
	case "nylas.list_calendars":
		result["calendars"] = nylasArrayOrEmpty(object["data"])
		result["nextCursor"] = providers.ProviderNullableString(object["next_cursor"])
	case "nylas.list_events":
		result["events"] = nylasArrayOrEmpty(object["data"])
		result["nextCursor"] = providers.ProviderNullableString(object["next_cursor"])
	}
	return result, nil
}

func nylasQueryNumbers(input map[string]any, query url.Values, fields map[string]string) error {
	for name, key := range fields {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}
		if !ok {
			continue
		}
		if name == "limit" && value < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
		}
		if name != "limit" && value < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be non-negative.", name)
		}
		query.Set(key, strconv.Itoa(value))
	}
	return nil
}

func nylasQueryBool(input map[string]any, query url.Values, name, key string) {
	if value, ok := input[name].(bool); ok {
		query.Set(key, strconv.FormatBool(value))
	}
}

func nylasArrayOrEmpty(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}
	return items
}
