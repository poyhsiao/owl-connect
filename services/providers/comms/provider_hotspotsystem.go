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

const hotspotsystemDefaultBaseURL = "https://api.hotspotsystem.com/v2.0"

type hotspotsystemExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHotspotsystemExecutor() *hotspotsystemExecutor {
	return &hotspotsystemExecutor{client: http.DefaultClient, baseURL: hotspotsystemDefaultBaseURL}
}

func (e *hotspotsystemExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "HotspotSystem", providers.APIKeyHeader("sn-apikey", ""))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "hotspotsystem.")
	path := ""
	query := url.Values{}
	switch action {
	case "get_current_owner":
		path = "/me"
	case "list_locations", "list_customers", "list_subscribers":
		path = map[string]string{"list_locations": "/locations", "list_customers": "/customers", "list_subscribers": "/subscribers"}[action]
		hotspotsystemPagination(query, req.Input)
	case "list_location_options":
		path = "/locations/options"
	case "list_location_customers", "list_location_subscribers":
		id, err := providers.ProviderInputString(req.Input, "locationId")
		if err != nil {
			return nil, err
		}
		segment := "customers"
		if action == "list_location_subscribers" {
			segment = "subscribers"
		}
		path = "/locations/" + providers.JSEncode(id) + "/" + segment
		hotspotsystemPagination(query, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers:        map[string]string{auth.HeaderName: auth.HeaderValue},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.APIKeyErrorMessage(raw, status)), secret)
	}
	object, err := providers.ProviderJSONObject(raw, "HotspotSystem")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	items, _ := object["items"].([]any)
	if items == nil {
		items = []any{}
	}

	switch action {
	case "get_current_owner":
		userID, ok, _ := providers.ProviderOptionalNumber(object, "userId")
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HotspotSystem owner.userId is missing.")
		}
		operator := providers.ProviderOptionalString(object, "operator")
		if operator == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HotspotSystem owner.operator is missing.")
		}
		return map[string]any{"owner": map[string]any{"userId": userID, "operator": operator}}, nil
	case "list_locations", "list_location_options":
		key := "locations"
		if action == "list_location_options" {
			key = "locationOptions"
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "HotspotSystem location item must be an object.")
			}
			out = append(out, map[string]any{"id": record["id"], "name": record["name"]})
		}
		if action == "list_location_options" {
			return map[string]any{key: out}, nil
		}
		return map[string]any{key: out, "pagination": hotspotsystemPaginationFromHeader(header)}, nil
	default:
		key := "customers"
		if action == "list_subscribers" || action == "list_location_subscribers" {
			key = "subscribers"
		}
		return map[string]any{key: hotspotsystemPeople(items), "pagination": hotspotsystemPaginationFromHeader(header)}, nil
	}
}

func hotspotsystemPagination(query url.Values, input map[string]any) {
	providers.SetQueryString(query, "fields", providers.ProviderOptionalString(input, "fields"))
	providers.SetQueryString(query, "sort", providers.ProviderOptionalString(input, "sort"))
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		query.Set("limit", strconv.Itoa(value))
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "offset"); err == nil && ok {
		query.Set("offset", strconv.Itoa(value))
	}
}

func hotspotsystemPeople(items []any) []any {
	fields := []string{
		"id", "user_name", "name", "email", "company_name", "address", "city", "state", "zip",
		"country_code", "phone", "social_network", "social_id", "social_username", "social_link",
		"social_gender", "social_age_range", "social_followers_count", "registered_at",
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, _ := item.(map[string]any)
		person := map[string]any{}
		for _, field := range fields {
			if value, ok := record[field].(string); ok {
				person[field] = value
			} else {
				person[field] = nil
			}
		}
		out = append(out, person)
	}

	return out
}

func hotspotsystemPaginationFromHeader(header http.Header) map[string]any {
	links := map[string]string{}
	for _, segment := range strings.Split(header.Get("Link"), ",") {
		start, end := strings.Index(segment, "<"), strings.Index(segment, ">")
		if start < 0 || end <= start+1 {
			continue
		}
		urlText := segment[start+1 : end]
		for _, rel := range []string{"self", "next", "prev"} {
			if strings.Contains(segment, `rel="`+rel+`"`) || strings.Contains(segment, "rel="+rel) {
				links[rel] = urlText
			}
		}
	}
	var selfURL, nextURL, prevURL *url.URL
	for rel, raw := range links {
		parsed, err := url.Parse(raw)
		if err != nil {
			continue
		}
		switch rel {
		case "self":
			selfURL = parsed
		case "next":
			nextURL = parsed
		case "prev":
			prevURL = parsed
		}
	}
	offsetInt := func(parsed *url.URL, key string) any {
		if parsed == nil {
			return nil
		}
		raw := parsed.Query().Get(key)
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			return nil
		}
		return value
	}
	pagination := map[string]any{
		"self": links["self"], "next": links["next"], "prev": links["prev"],
		"nextOffset": offsetInt(nextURL, "offset"), "prevOffset": offsetInt(prevURL, "offset"),
	}
	if selfURL != nil {
		pagination["limit"], pagination["offset"] = offsetInt(selfURL, "limit"), offsetInt(selfURL, "offset")
	} else {
		pagination["limit"], pagination["offset"] = nil, nil
	}

	return pagination
}
