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

const calAPIBaseURL = "https://api.cal.com"

type CalRoute struct {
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

var calRequiredFields = map[string][]string{
	"cal.add_attendee":                            []string{"bookingUid", "name", "email", "timeZone"},
	"cal.cancel_booking":                          []string{"bookingUid"},
	"cal.cancel_booking_via_uid":                  []string{"bookingUid"},
	"cal.confirm_booking_by_uid":                  []string{"bookingUid"},
	"cal.create_booking":                          []string{"start", "attendee"},
	"cal.create_event_type":                       []string{"title", "slug", "lengthInMinutes"},
	"cal.create_schedule":                         []string{"name", "timeZone", "availability"},
	"cal.create_user_availability_schedule":       []string{"name", "timeZone", "availability"},
	"cal.decline_booking_with_reason":             []string{"bookingUid"},
	"cal.delete_event_type":                       []string{"eventTypeId"},
	"cal.delete_event_type_by_id":                 []string{"eventTypeId"},
	"cal.delete_schedule":                         []string{"scheduleId"},
	"cal.delete_schedule_by_id":                   []string{"scheduleId"},
	"cal.fetch_all_bookings":                      nil,
	"cal.fetch_event_type_details":                []string{"eventTypeId"},
	"cal.fetch_schedule_by_id":                    []string{"scheduleId"},
	"cal.get_available_slots_info":                []string{"start", "end"},
	"cal.get_booking":                             []string{"bookingUid"},
	"cal.get_booking_references":                  []string{"bookingUid"},
	"cal.get_default_schedule":                    nil,
	"cal.get_default_schedule_details":            nil,
	"cal.get_event_type":                          []string{"eventTypeId"},
	"cal.get_event_type_private_links":            []string{"eventTypeId"},
	"cal.get_my_profile":                          nil,
	"cal.get_schedule":                            []string{"scheduleId"},
	"cal.list_attendees":                          []string{"bookingUid"},
	"cal.list_booking_references":                 []string{"bookingUid"},
	"cal.list_bookings":                           nil,
	"cal.list_event_types":                        nil,
	"cal.list_schedules":                          nil,
	"cal.mark_booking_absent_for_uid":             []string{"bookingUid"},
	"cal.post_new_booking_request":                []string{"start", "attendee"},
	"cal.reassign_booking_with_uid":               []string{"bookingUid", "userId"},
	"cal.reschedule_booking":                      []string{"bookingUid", "start"},
	"cal.reschedule_booking_by_uid":               []string{"bookingUid", "start"},
	"cal.retrieve_booking_details_by_uid":         []string{"bookingUid"},
	"cal.retrieve_calendar_busy_times":            []string{"dateFrom", "dateTo", "calendarsToLoad"},
	"cal.retrieve_calendar_list":                  nil,
	"cal.retrieve_event_type_by_id":               []string{"eventTypeId"},
	"cal.retrieve_my_information":                 nil,
	"cal.retrieve_schedules_list":                 nil,
	"cal.update_destination_calendar_integration": []string{"integration", "externalId"},
	"cal.update_event_type":                       []string{"eventTypeId"},
	"cal.update_my_profile":                       nil,
	"cal.update_schedule":                         []string{"scheduleId"},
	"cal.update_schedule_by_id":                   []string{"scheduleId"},
	"cal.update_user_profile_details":             nil,
}

var calRoutes = map[string]CalRoute{
	"cal.add_attendee": {
		Method:   "POST",
		Path:     "/v2/bookings/{bookingUid}/attendees",
		PathKeys: []string{"bookingUid"},
	},
	"cal.cancel_booking": {
		Method:   "POST",
		Path:     "/v2/bookings/{bookingUid}/cancel",
		PathKeys: []string{"bookingUid"},
		Body:     []string{"seatUid", "cancellationReason", "cancelSubsequentBookings"},
	},
	"cal.cancel_booking_via_uid": {
		Method:   "POST",
		Path:     "/v2/bookings/{bookingUid}/cancel",
		PathKeys: []string{"bookingUid"},
		Body:     []string{"seatUid", "cancellationReason", "cancelSubsequentBookings"},
	},
	"cal.confirm_booking_by_uid": {
		Method:   "POST",
		Path:     "/v2/bookings/{bookingUid}/confirm",
		PathKeys: []string{"bookingUid"},
	},
	"cal.create_booking": {
		Method: "POST",
		Path:   "/v2/bookings",
		Body:   []string{"start", "attendee", "eventTypeId", "eventTypeSlug", "username", "teamSlug", "organizationSlug", "bookingFieldsResponses", "guests", "meetingUrl", "location", "metadata", "lengthInMinutes", "routing", "emailVerificationCode", "instant"},
	},
	"cal.create_event_type": {
		Method: "POST",
		Path:   "/v2/event-types",
		Body:   []string{"title", "slug", "lengthInMinutes", "description"},
	},
	"cal.create_schedule": {
		Method: "POST",
		Path:   "/v2/schedules",
		Body:   []string{"name", "timeZone", "isDefault", "availability", "overrides"},
	},
	"cal.create_user_availability_schedule": {
		Method: "POST",
		Path:   "/v2/schedules",
		Body:   []string{"name", "timeZone", "isDefault", "availability", "overrides"},
	},
	"cal.decline_booking_with_reason": {
		Method:   "POST",
		Path:     "/v2/bookings/{bookingUid}/decline",
		PathKeys: []string{"bookingUid"},
		Body:     []string{"reason"},
	},
	"cal.delete_event_type": {
		Method:   "DELETE",
		Path:     "/v2/event-types/{eventTypeId}",
		PathKeys: []string{"eventTypeId"},
	},
	"cal.delete_event_type_by_id": {
		Method:   "DELETE",
		Path:     "/v2/event-types/{eventTypeId}",
		PathKeys: []string{"eventTypeId"},
	},
	"cal.delete_schedule": {
		Method:   "DELETE",
		Path:     "/v2/schedules/{scheduleId}",
		PathKeys: []string{"scheduleId"},
	},
	"cal.delete_schedule_by_id": {
		Method:   "DELETE",
		Path:     "/v2/schedules/{scheduleId}",
		PathKeys: []string{"scheduleId"},
	},
	"cal.fetch_all_bookings": {
		Method: "GET",
		Path:   "/v2/bookings",
		Query:  []string{"skip", "take", "teamId", "teamsIds", "sortStart", "sortEnd", "sortCreated", "afterStart", "beforeEnd", "attendeeName", "attendeeEmail", "eventTypeId", "eventTypeIds"},
	},
	"cal.fetch_event_type_details": {
		Method:   "GET",
		Path:     "/v2/event-types/{eventTypeId}",
		PathKeys: []string{"eventTypeId"},
		Query:    []string{"username", "teamId"},
	},
	"cal.fetch_schedule_by_id": {
		Method:   "GET",
		Path:     "/v2/schedules/{scheduleId}",
		PathKeys: []string{"scheduleId"},
	},
	"cal.get_available_slots_info": {
		Method: "GET",
		Path:   "/v2/slots",
		Query:  []string{"eventTypeId", "eventTypeSlug", "username", "usernames", "teamSlug", "organizationSlug", "start", "end", "timeZone", "duration", "format", "bookingUidToReschedule"},
	},
	"cal.get_booking": {
		Method:   "GET",
		Path:     "/v2/bookings/{bookingUid}",
		PathKeys: []string{"bookingUid"},
	},
	"cal.get_booking_references": {
		Method:   "GET",
		Path:     "/v2/bookings/{bookingUid}/references",
		PathKeys: []string{"bookingUid"},
		Query:    []string{"type"},
	},
	"cal.get_default_schedule": {
		Method: "GET",
		Path:   "/v2/schedules/default",
	},
	"cal.get_default_schedule_details": {
		Method: "GET",
		Path:   "/v2/schedules/default",
	},
	"cal.get_event_type": {
		Method:   "GET",
		Path:     "/v2/event-types/{eventTypeId}",
		PathKeys: []string{"eventTypeId"},
		Query:    []string{"username", "teamId"},
	},
	"cal.get_event_type_private_links": {
		Method:   "GET",
		Path:     "/v2/event-types/{eventTypeId}/private-links",
		PathKeys: []string{"eventTypeId"},
	},
	"cal.get_my_profile": {
		Method: "GET",
		Path:   "/v2/me",
	},
	"cal.get_schedule": {
		Method:   "GET",
		Path:     "/v2/schedules/{scheduleId}",
		PathKeys: []string{"scheduleId"},
	},
	"cal.list_attendees": {
		Method:   "GET",
		Path:     "/v2/bookings/{bookingUid}/attendees",
		PathKeys: []string{"bookingUid"},
	},
	"cal.list_booking_references": {
		Method:   "GET",
		Path:     "/v2/bookings/{bookingUid}/references",
		PathKeys: []string{"bookingUid"},
		Query:    []string{"type"},
	},
	"cal.list_bookings": {
		Method: "GET",
		Path:   "/v2/bookings",
		Query:  []string{"status", "attendeeEmail", "eventTypeId", "eventTypeSlug", "sortStart", "sortEnd", "afterStart", "beforeStart", "afterEnd", "beforeEnd", "limit", "cursor"},
	},
	"cal.list_event_types": {
		Method: "GET",
		Path:   "/v2/event-types",
		Query:  []string{"limit", "cursor", "teamId", "username", "status", "schedulingType", "onlyActive"},
	},
	"cal.list_schedules": {
		Method: "GET",
		Path:   "/v2/schedules",
		Query:  []string{"limit", "cursor"},
	},
	"cal.mark_booking_absent_for_uid": {
		Method:   "POST",
		Path:     "/v2/bookings/{bookingUid}/mark-absent",
		PathKeys: []string{"bookingUid"},
		Body:     []string{"host", "attendees"},
	},
	"cal.post_new_booking_request": {
		Method: "POST",
		Path:   "/v2/bookings",
		Body:   []string{"start", "attendee", "eventTypeId", "eventTypeSlug", "username", "teamSlug", "organizationSlug", "bookingFieldsResponses", "guests", "meetingUrl", "location", "metadata", "lengthInMinutes", "routing", "emailVerificationCode", "instant"},
	},
	"cal.reassign_booking_with_uid": {
		Method:   "POST",
		Path:     "/v2/bookings/{bookingUid}/reassign/{userId}",
		PathKeys: []string{"bookingUid", "userId"},
		Body:     []string{"reason"},
	},
	"cal.reschedule_booking": {
		Method:   "POST",
		Path:     "/v2/bookings/{bookingUid}/reschedule",
		PathKeys: []string{"bookingUid"},
		Body:     []string{"start", "rescheduledBy", "reason", "reschedulingReason", "emailVerificationCode"},
	},
	"cal.reschedule_booking_by_uid": {
		Method:   "POST",
		Path:     "/v2/bookings/{bookingUid}/reschedule",
		PathKeys: []string{"bookingUid"},
		Body:     []string{"start", "rescheduledBy", "reason", "reschedulingReason", "emailVerificationCode"},
	},
	"cal.retrieve_booking_details_by_uid": {
		Method:   "GET",
		Path:     "/v2/bookings/{bookingUid}",
		PathKeys: []string{"bookingUid"},
	},
	"cal.retrieve_calendar_busy_times": {
		Method: "GET",
		Path:   "/v2/calendars/busy-times",
		Query:  []string{"timeZone", "loggedInUsersTz", "dateFrom", "dateTo"},
	},
	"cal.retrieve_calendar_list": {
		Method: "GET",
		Path:   "/v2/calendars",
	},
	"cal.retrieve_event_type_by_id": {
		Method:   "GET",
		Path:     "/v2/event-types/{eventTypeId}",
		PathKeys: []string{"eventTypeId"},
		Query:    []string{"username", "teamId"},
	},
	"cal.retrieve_my_information": {
		Method: "GET",
		Path:   "/v2/me",
	},
	"cal.retrieve_schedules_list": {
		Method: "GET",
		Path:   "/v2/schedules",
		Query:  []string{"limit", "cursor"},
	},
	"cal.update_destination_calendar_integration": {
		Method: "POST",
		Path:   "/v2/destination-calendars",
		Body:   []string{"integration", "externalId", "delegationCredentialId"},
	},
	"cal.update_event_type": {
		Method:   "PATCH",
		Path:     "/v2/event-types/{eventTypeId}",
		PathKeys: []string{"eventTypeId"},
	},
	"cal.update_my_profile": {
		Method: "PATCH",
		Path:   "/v2/me",
		Body:   []string{"name", "bio", "avatarUrl", "brandColor", "darkBrandColor", "theme", "timeZone", "weekStart", "timeFormat", "locale", "email", "defaultScheduleId"},
	},
	"cal.update_schedule": {
		Method:   "PATCH",
		Path:     "/v2/schedules/{scheduleId}",
		PathKeys: []string{"scheduleId"},
	},
	"cal.update_schedule_by_id": {
		Method:   "PATCH",
		Path:     "/v2/schedules/{scheduleId}",
		PathKeys: []string{"scheduleId"},
	},
	"cal.update_user_profile_details": {
		Method: "PATCH",
		Path:   "/v2/me",
		Body:   []string{"name", "bio", "avatarUrl", "brandColor", "darkBrandColor", "theme", "timeZone", "weekStart", "timeFormat", "locale", "email", "defaultScheduleId"},
	},
}

type CalExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCalExecutor() *CalExecutor {
	return &CalExecutor{client: http.DefaultClient, baseURL: calAPIBaseURL}
}

func (e *CalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := calRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Cal.com")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range calRequiredFields[req.ActionID] {
		if err := calRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := calRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := calPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := calPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret, "cal-api-version": calAPIVersion(path)}

	body, err := calBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(calStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Cal.com"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Cal.com"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func calBuildBody(input map[string]any, route CalRoute, secret string) (any, error) {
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

func calRequireField(input map[string]any, name string) error {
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

func calPathValue(input map[string]any, name string) (string, error) {
	if err := calRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func calStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func calAPIVersion(path string) string {
	switch {
	case strings.HasPrefix(path, "/v2/event-types"):
		return "2024-06-14"
	case strings.HasPrefix(path, "/v2/schedules"):
		return "2024-06-11"
	case strings.HasPrefix(path, "/v2/slots"):
		return "2024-09-04"
	default:
		return "2024-08-13"
	}
}
