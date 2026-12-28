package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const calendlyAPIBaseURL = "https://api.calendly.com"

type CalendlyRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var calendlyRequiredFields = map[string][]string{
	"calendly.cancel_scheduled_event":                  []string{"scheduledEventUri", "reason"},
	"calendly.create_event_invitee":                    []string{"eventTypeUri", "startTime", "invitee"},
	"calendly.create_invitee_no_show":                  []string{"inviteeUri"},
	"calendly.create_organization_invitation":          []string{"organizationUri", "email"},
	"calendly.create_share":                            []string{"eventTypeUri"},
	"calendly.create_single_use_scheduling_link":       []string{"eventTypeUri"},
	"calendly.create_webhook_subscription":             []string{"url", "scope", "organizationUri", "events"},
	"calendly.delete_invitee_no_show":                  []string{"inviteeNoShowUri"},
	"calendly.delete_organization_membership":          []string{"organizationMembershipUri"},
	"calendly.delete_webhook_subscription":             []string{"webhookSubscriptionUri"},
	"calendly.get_current_user":                        nil,
	"calendly.get_event_invitee":                       []string{"scheduledEventUri", "inviteeUri"},
	"calendly.get_event_type":                          []string{"eventTypeUri"},
	"calendly.get_invitee_no_show":                     []string{"inviteeNoShowUri"},
	"calendly.get_organization":                        []string{"organizationUri"},
	"calendly.get_organization_membership":             []string{"organizationMembershipUri"},
	"calendly.get_routing_form":                        []string{"routingFormUri"},
	"calendly.get_routing_form_submission":             []string{"routingFormSubmissionUri"},
	"calendly.get_scheduled_event":                     []string{"scheduledEventUri"},
	"calendly.get_user":                                []string{"userUri"},
	"calendly.get_user_availability_schedule":          []string{"availabilityScheduleUri"},
	"calendly.get_webhook_subscription":                []string{"webhookSubscriptionUri"},
	"calendly.list_event_invitees":                     []string{"scheduledEventUri"},
	"calendly.list_event_type_availability_schedules":  []string{"eventTypeUri"},
	"calendly.list_event_type_available_times":         []string{"eventTypeUri", "startTime", "endTime"},
	"calendly.list_event_types":                        nil,
	"calendly.list_organization_invitations":           []string{"organizationUri"},
	"calendly.list_organization_memberships":           nil,
	"calendly.list_routing_form_submissions":           []string{"routingFormUri"},
	"calendly.list_routing_forms":                      []string{"organizationUri"},
	"calendly.list_scheduled_events":                   nil,
	"calendly.list_user_availability_schedules":        []string{"userUri"},
	"calendly.list_user_busy_times":                    []string{"userUri", "startTime", "endTime"},
	"calendly.list_user_meeting_locations":             []string{"userUri"},
	"calendly.list_webhook_subscriptions":              []string{"scope", "organizationUri"},
	"calendly.revoke_organization_invitation":          []string{"organizationUri", "organizationInvitationUri"},
	"calendly.update_event_type_availability_schedule": []string{"eventTypeUri", "availability_rule"},
}

var calendlyRoutes = map[string]CalendlyRoute{
	"calendly.cancel_scheduled_event": {
		Method:   "POST",
		Path:     "/scheduled_events/{scheduledEventId}/cancellation",
		PathKeys: []string{"scheduledEventId"},
		Body:     []string{"reason"},
	},
	"calendly.create_event_invitee": {
		Method: "POST",
		Path:   "/invitees",
		Body:   []string{"eventTypeUri", "startTime", "invitee", "eventGuests", "questionsAndAnswers", "tracking", "location"},
	},
	"calendly.create_invitee_no_show": {
		Method: "POST",
		Path:   "/invitee_no_shows",
		Body:   []string{"inviteeUri"},
	},
	"calendly.create_organization_invitation": {
		Method:   "POST",
		Path:     "/organizations/{organizationId}/invitations",
		PathKeys: []string{"organizationId"},
		Body:     []string{"email"},
	},
	"calendly.create_share": {
		Method: "POST",
		Path:   "/shares",
		Body:   []string{"eventTypeUri", "name", "duration", "durationOptions", "periodType", "startDate", "endDate", "maxBookingTime", "hideLocation", "locationConfigurations", "availabilityRule"},
	},
	"calendly.create_single_use_scheduling_link": {
		Method: "POST",
		Path:   "/scheduling_links",
		Body:   []string{"eventTypeUri"},
	},
	"calendly.create_webhook_subscription": {
		Method: "POST",
		Path:   "/webhook_subscriptions",
		Body:   []string{"url", "scope", "organizationUri", "userUri", "events"},
	},
	"calendly.delete_invitee_no_show": {
		Method:   "DELETE",
		Path:     "/invitee_no_shows/{inviteeNoShowId}",
		PathKeys: []string{"inviteeNoShowId"},
	},
	"calendly.delete_organization_membership": {
		Method:   "DELETE",
		Path:     "/organization_memberships/{membershipId}",
		PathKeys: []string{"membershipId"},
	},
	"calendly.delete_webhook_subscription": {
		Method:   "DELETE",
		Path:     "/webhook_subscriptions/{webhookSubscriptionId}",
		PathKeys: []string{"webhookSubscriptionId"},
	},
	"calendly.get_current_user": {
		Method: "GET",
		Path:   "/users/me",
	},
	"calendly.get_event_invitee": {
		Method:   "GET",
		Path:     "/scheduled_events/{scheduledEventId}/invitees/{inviteeId}",
		PathKeys: []string{"scheduledEventId", "inviteeId"},
	},
	"calendly.get_event_type": {
		Method:   "GET",
		Path:     "/event_types/{eventTypeId}",
		PathKeys: []string{"eventTypeId"},
	},
	"calendly.get_invitee_no_show": {
		Method:   "GET",
		Path:     "/invitee_no_shows/{inviteeNoShowId}",
		PathKeys: []string{"inviteeNoShowId"},
	},
	"calendly.get_organization": {
		Method:   "GET",
		Path:     "/organizations/{organizationId}",
		PathKeys: []string{"organizationId"},
	},
	"calendly.get_organization_membership": {
		Method:   "GET",
		Path:     "/organization_memberships/{membershipId}",
		PathKeys: []string{"membershipId"},
	},
	"calendly.get_routing_form": {
		Method:   "GET",
		Path:     "/routing_forms/{routingFormId}",
		PathKeys: []string{"routingFormId"},
	},
	"calendly.get_routing_form_submission": {
		Method:   "GET",
		Path:     "/routing_form_submissions/{routingFormSubmissionId}",
		PathKeys: []string{"routingFormSubmissionId"},
	},
	"calendly.get_scheduled_event": {
		Method:   "GET",
		Path:     "/scheduled_events/{scheduledEventId}",
		PathKeys: []string{"scheduledEventId"},
	},
	"calendly.get_user": {
		Method:   "GET",
		Path:     "/users/{userId}",
		PathKeys: []string{"userId"},
	},
	"calendly.get_user_availability_schedule": {
		Method:   "GET",
		Path:     "/user_availability_schedules/{availabilityScheduleId}",
		PathKeys: []string{"availabilityScheduleId"},
	},
	"calendly.get_webhook_subscription": {
		Method:   "GET",
		Path:     "/webhook_subscriptions/{webhookSubscriptionId}",
		PathKeys: []string{"webhookSubscriptionId"},
	},
	"calendly.list_event_invitees": {
		Method:   "GET",
		Path:     "/scheduled_events/{scheduledEventId}/invitees",
		PathKeys: []string{"scheduledEventId"},
		Query:    []string{"email", "status", "count", "pageToken", "sort"},
	},
	"calendly.list_event_type_availability_schedules": {
		Method: "GET",
		Path:   "/event_type_availability_schedules",
		Query:  []string{"eventTypeUri"},
	},
	"calendly.list_event_type_available_times": {
		Method: "GET",
		Path:   "/event_type_available_times",
		Query:  []string{"eventTypeUri", "startTime", "endTime"},
	},
	"calendly.list_event_types": {
		Method: "GET",
		Path:   "/event_types",
		Query:  []string{"organizationUri", "userUri", "active", "adminManaged", "userAvailabilityScheduleUri", "count", "pageToken", "sort"},
	},
	"calendly.list_organization_invitations": {
		Method:   "GET",
		Path:     "/organizations/{organizationId}/invitations",
		PathKeys: []string{"organizationId"},
		Query:    []string{"count", "pageToken", "sort", "email", "status"},
	},
	"calendly.list_organization_memberships": {
		Method: "GET",
		Path:   "/organization_memberships",
		Query:  []string{"organizationUri", "userUri", "email", "count", "pageToken"},
	},
	"calendly.list_routing_form_submissions": {
		Method:   "GET",
		Path:     "/routing_forms/{routingFormId}/submissions",
		PathKeys: []string{"routingFormId"},
		Query:    []string{"count", "pageToken", "sort"},
	},
	"calendly.list_routing_forms": {
		Method: "GET",
		Path:   "/routing_forms",
		Query:  []string{"organizationUri", "count", "pageToken", "sort"},
	},
	"calendly.list_scheduled_events": {
		Method: "GET",
		Path:   "/scheduled_events",
		Query:  []string{"organizationUri", "userUri", "inviteeEmail", "status", "minStartTime", "maxStartTime", "count", "pageToken", "sort"},
	},
	"calendly.list_user_availability_schedules": {
		Method: "GET",
		Path:   "/user_availability_schedules",
		Query:  []string{"userUri"},
	},
	"calendly.list_user_busy_times": {
		Method: "GET",
		Path:   "/user_busy_times",
		Query:  []string{"userUri", "startTime", "endTime"},
	},
	"calendly.list_user_meeting_locations": {
		Method: "GET",
		Path:   "/locations",
		Query:  []string{"userUri"},
	},
	"calendly.list_webhook_subscriptions": {
		Method: "GET",
		Path:   "/webhook_subscriptions",
		Query:  []string{"organizationUri", "userUri", "scope", "count", "pageToken", "sort"},
	},
	"calendly.revoke_organization_invitation": {
		Method:   "DELETE",
		Path:     "/organizations/{organizationId}/invitations/{invitationId}",
		PathKeys: []string{"organizationId", "invitationId"},
	},
	"calendly.update_event_type_availability_schedule": {
		Method:   "PATCH",
		Path:     "/event_type_availability_schedules/{eventTypeId}",
		PathKeys: []string{"eventTypeId"},
		Body:     []string{"eventTypeUri", "availability_rule", "availability_setting"},
	},
}

type CalendlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCalendlyExecutor() *CalendlyExecutor {
	return &CalendlyExecutor{client: http.DefaultClient, baseURL: calendlyAPIBaseURL}
}

func (e *CalendlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := calendlyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Calendly")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range calendlyRequiredFields[req.ActionID] {
		if err := calendlyRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := calendlyRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := calendlyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := calendlyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := calendlyBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(calendlyStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Calendly"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Calendly"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func calendlyBuildBody(input map[string]any, route CalendlyRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func calendlyRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func calendlyPathValue(input map[string]any, name string) (string, error) {
	if err := calendlyRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func calendlyStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
