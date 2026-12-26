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

const fathomDefaultBaseURL = "https://api.usefathom.com"

type fathomExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFathomExecutor() *fathomExecutor {
	return &fathomExecutor{client: http.DefaultClient, baseURL: fathomDefaultBaseURL}
}

func (e *fathomExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fathom", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Method:  http.MethodGet,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	base := strings.TrimRight(e.baseURL, "/")

	switch req.ActionID {
	case "fathom.get_account":
		call.URL = base + "/v1/account"
	case "fathom.list_sites", "fathom.list_events", "fathom.list_milestones":
		query := url.Values{}
		if err := fathomPagination(req.Input, query); err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "fathom.list_sites":
			call.URL = base + "/v1/sites"
		default:
			siteID, err := providers.ProviderInputString(req.Input, "site_id")
			if err != nil {
				return nil, err
			}
			segment := "/events"
			if req.ActionID == "fathom.list_milestones" {
				segment = "/milestones"
			}
			call.URL = base + "/v1/sites/" + providers.JSEncode(siteID) + segment
		}
		call.URL += "?" + query.Encode()
	case "fathom.get_site", "fathom.create_site", "fathom.update_site":
		siteID := ""
		if req.ActionID != "fathom.create_site" {
			siteID, err = providers.ProviderInputString(req.Input, "site_id")
			if err != nil {
				return nil, err
			}
		}
		call.URL = base + "/v1/sites"
		if siteID != "" {
			call.URL += "/" + providers.JSEncode(siteID)
		}
		if req.ActionID != "fathom.get_site" {
			form, err := fathomSiteForm(req.Input, req.ActionID == "fathom.create_site")
			if err != nil {
				return nil, err
			}
			call.Method = http.MethodPost
			call.Form = form
		}
	case "fathom.get_event", "fathom.create_event", "fathom.update_event":
		siteID, err := providers.ProviderInputString(req.Input, "site_id")
		if err != nil {
			return nil, err
		}
		call.URL = base + "/v1/sites/" + providers.JSEncode(siteID) + "/events"
		if req.ActionID != "fathom.create_event" {
			eventID, err := providers.ProviderInputString(req.Input, "event_id")
			if err != nil {
				return nil, err
			}
			call.URL += "/" + providers.JSEncode(eventID)
		}
		if req.ActionID != "fathom.get_event" {
			name, err := fathomName(req.Input, req.ActionID == "fathom.create_event")
			if err != nil {
				return nil, err
			}
			form := url.Values{}
			if name != "" {
				form.Set("name", name)
			}
			call.Method = http.MethodPost
			call.Form = form
		}
	case "fathom.get_milestone", "fathom.create_milestone", "fathom.update_milestone":
		siteID, err := providers.ProviderInputString(req.Input, "site_id")
		if err != nil {
			return nil, err
		}
		call.URL = base + "/v1/sites/" + providers.JSEncode(siteID) + "/milestones"
		if req.ActionID != "fathom.create_milestone" {
			milestoneID, err := providers.ProviderInputString(req.Input, "milestone_id")
			if err != nil {
				return nil, err
			}
			call.URL += "/" + providers.JSEncode(milestoneID)
		}
		if req.ActionID != "fathom.get_milestone" {
			form := url.Values{}
			name, err := fathomName(req.Input, req.ActionID == "fathom.create_milestone")
			if err != nil {
				return nil, err
			}
			if name != "" {
				form.Set("name", name)
			}
			if date := providers.ProviderOptionalString(req.Input, "milestone_date"); date != "" {
				form.Set("milestone_date", date)
			}
			if req.ActionID == "fathom.create_milestone" && form.Get("milestone_date") == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "milestone_date must be a non-empty string.")
			}
			call.Method = http.MethodPost
			call.Form = form
		}
	case "fathom.run_aggregation":
		query, err := fathomAggregationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		call.URL = base + "/v1/aggregations?" + query.Encode()
	case "fathom.get_current_visitors":
		siteID, err := providers.ProviderInputString(req.Input, "site_id")
		if err != nil {
			return nil, err
		}
		query := url.Values{"site_id": {siteID}}
		if detailed, ok := req.Input["detailed"]; ok {
			value, isBool := detailed.(bool)
			if !isBool {
				return nil, contract.Errorf(contract.ErrInvalidInput, "detailed must be a boolean.")
			}
			query.Set("detailed", strconv.FormatBool(value))
		}
		call.URL = base + "/v1/current_visitors?" + query.Encode()
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, fathomStatusError(status, providers.ProviderRedactKey(fathomErrorMessage(value), secret))
	}
	if value == nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Fathom returned an empty response body.")
	}

	return value, nil
}

func fathomPagination(input map[string]any, query url.Values) error {
	if providers.ProviderOptionalString(input, "starting_after") != "" && providers.ProviderOptionalString(input, "ending_before") != "" {
		return contract.Errorf(contract.ErrInvalidInput, "ending_before cannot be combined with starting_after.")
	}
	limit, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return err
	}
	if ok {
		if limit < 1 || limit > 100 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if value := providers.ProviderOptionalString(input, "starting_after"); value != "" {
		query.Set("starting_after", value)
	}
	if value := providers.ProviderOptionalString(input, "ending_before"); value != "" {
		query.Set("ending_before", value)
	}

	return nil
}

func fathomName(input map[string]any, required bool) (string, error) {
	value, ok := input["name"].(string)
	if !ok || strings.TrimSpace(value) == "" {
		if required {
			return "", contract.Errorf(contract.ErrInvalidInput, "name must be a non-empty string.")
		}
		return "", nil
	}
	if len(value) > 255 {
		return "", contract.Errorf(contract.ErrInvalidInput, "name must be at most 255 characters.")
	}

	return value, nil
}

func fathomSiteForm(input map[string]any, create bool) (url.Values, error) {
	form := url.Values{}
	name, err := fathomName(input, create)
	if err != nil {
		return nil, err
	}
	if name != "" {
		form.Set("name", name)
	}
	if sharing := providers.ProviderOptionalString(input, "sharing"); sharing != "" {
		switch sharing {
		case "none", "private", "public":
			form.Set("sharing", sharing)
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "sharing must be one of none, private, public.")
		}
	}
	for _, key := range []string{"share_password", "timezone"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			form.Set(key, value)
		}
	}

	return form, nil
}

func fathomStringList(input map[string]any, key string, required bool, allowed map[string]bool) (string, error) {
	raw, present := input[key]
	if !present || raw == nil {
		if required {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", key)
		}
		return "", nil
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", key)
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		value, ok := item.(string)
		if !ok || value == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s items must be non-empty strings.", key)
		}
		if allowed != nil && !allowed[value] {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s contains an unsupported value %q.", key, value)
		}
		values = append(values, value)
	}

	return strings.Join(values, ","), nil
}

func fathomAggregationQuery(input map[string]any) (url.Values, error) {
	entity, err := providers.ProviderInputString(input, "entity")
	if err != nil {
		return nil, err
	}
	if entity != "pageview" && entity != "event" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "entity must be pageview or event.")
	}
	query := url.Values{"entity": {entity}}
	entityID := providers.ProviderOptionalString(input, "entity_id")
	siteID := providers.ProviderOptionalString(input, "site_id")
	entityName := providers.ProviderOptionalString(input, "entity_name")
	switch entity {
	case "pageview":
		if entityID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "entity_id is required for pageview reports.")
		}
	case "event":
		if siteID == "" || entityName == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "site_id and entity_name are required for event reports.")
		}
	}
	aggregates, err := fathomStringList(input, "aggregates", true, map[string]bool{
		"visits": true, "uniques": true, "pageviews": true, "avg_duration": true,
		"bounce_rate": true, "conversions": true, "unique_conversions": true, "value": true,
	})
	if err != nil {
		return nil, err
	}
	query.Set("aggregates", aggregates)
	for _, key := range []string{"entity_id", "site_id", "entity_name", "date_grouping", "sort_by", "timezone", "date_from", "date_to"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	if dateGrouping := query.Get("date_grouping"); dateGrouping != "" {
		switch dateGrouping {
		case "hour", "day", "month", "year":
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "date_grouping must be hour, day, month or year.")
		}
	}
	fieldGrouping, err := fathomStringList(input, "field_grouping", false, nil)
	if err != nil {
		return nil, err
	}
	if fieldGrouping != "" {
		query.Set("field_grouping", fieldGrouping)
	}
	limit, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return nil, err
	}
	if ok {
		if limit < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if filters, present := input["filters"]; present && filters != nil {
		list, ok := filters.([]any)
		if !ok || len(list) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be a non-empty array.")
		}
		for _, item := range list {
			filter, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters items must be objects.")
			}
			if providers.ProviderOptionalString(filter, "property") == "" || providers.ProviderOptionalString(filter, "value") == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters require property and value.")
			}
			switch providers.ProviderOptionalString(filter, "operator") {
			case "is", "is not", "is like", "is not like", "matching", "not matching":
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "filter operator is invalid.")
			}
		}
		encoded, err := json.Marshal(filters)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters are not JSON serializable.")
		}
		query.Set("filters", string(encoded))
	}

	return query, nil
}

func fathomErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	message, _ := record["error"].(string)

	return message
}

func fathomStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}

	return providers.ProviderStatusError(status, message)
}
