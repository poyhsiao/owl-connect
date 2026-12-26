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

const teamupBaseURL = "https://api.teamup.com"

type teamupExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTeamupExecutor() *teamupExecutor {
	return &teamupExecutor{client: http.DefaultClient, baseURL: teamupBaseURL}
}

var teamupWritableEventFields = []string{
	"subcalendarIds", "startDateTime", "endDateTime", "allDay", "title", "location", "who", "notes", "recurrenceRule",
}

var teamupActions = map[string]bool{
	"teamup.list_events": true, "teamup.get_event": true, "teamup.create_event": true,
	"teamup.update_event": true, "teamup.delete_event": true, "teamup.list_subcalendars": true,
}

func (e *teamupExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !teamupActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Teamup Calendar", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Teamup Calendar Connection needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	calendarKey, err := providers.ProviderInputString(input, "calendarKey")
	if err != nil {
		return nil, err
	}
	prefix := "/" + providers.JSEncode(calendarKey)
	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "teamup.list_events":
		path = prefix + "/events"
		for inputKey, queryKey := range map[string]string{"startDate": "startDate", "endDate": "endDate", "timezone": "tz"} {
			if value := providers.ProviderOptionalString(input, inputKey); value != "" {
				query.Set(queryKey, value)
			}
		}
	case "teamup.get_event":
		eventID, err := providers.ProviderInputString(input, "eventId")
		if err != nil {
			return nil, err
		}
		path = prefix + "/events/" + providers.JSEncode(eventID)
		if tz := providers.ProviderOptionalString(input, "timezone"); tz != "" {
			query.Set("tz", tz)
		}
	case "teamup.create_event":
		method, path = http.MethodPost, prefix+"/events"
		if tz := providers.ProviderOptionalString(input, "timezone"); tz != "" {
			query.Set("tz", tz)
		}
		body = teamupEventBody(input)
	case "teamup.update_event":
		eventID, err := providers.ProviderInputString(input, "eventId")
		if err != nil {
			return nil, err
		}
		hasUpdate := false
		for _, key := range teamupWritableEventFields {
			if input[key] != nil {
				hasUpdate = true
				break
			}
		}
		if !hasUpdate {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_event requires at least one writable event field.")
		}
		eventPath := prefix + "/events/" + providers.JSEncode(eventID)
		if tz := providers.ProviderOptionalString(input, "timezone"); tz != "" {
			query.Set("tz", tz)
		}
		original, err := teamupCall(ctx, e.client, e.baseURL, http.MethodGet, eventPath, url.Values{}, nil, secret)
		if err != nil {
			return nil, err
		}
		originalEvent, _ := original["event"].(map[string]any)
		merged := teamupWritableFields(originalEvent)
		for key, value := range teamupEventBody(input) {
			merged[key] = value
		}
		merged["id"] = eventID
		method, path, body = http.MethodPut, eventPath, merged
	case "teamup.delete_event":
		method = http.MethodDelete
		eventID, err := providers.ProviderInputString(input, "eventId")
		if err != nil {
			return nil, err
		}
		path = prefix + "/events/" + providers.JSEncode(eventID)
	case "teamup.list_subcalendars":
		path = prefix + "/subcalendars"
		if value, ok := input["includeInactive"].(bool); ok {
			query.Set("includeInactive", providers.ProviderStringValue(value))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	payload, err := teamupCall(ctx, e.client, e.baseURL, method, path, query, body, secret)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "teamup.list_events":
		items, _ := payload["events"].([]any)
		return map[string]any{"events": items}, nil
	case "teamup.list_subcalendars":
		items, _ := payload["subcalendars"].([]any)
		return map[string]any{"subcalendars": items}, nil
	case "teamup.get_event", "teamup.create_event", "teamup.update_event":
		event, ok := payload["event"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Teamup event response must contain an event object.")
		}
		out := map[string]any{"event": event}
		if req.ActionID == "teamup.update_event" {
			out["undoId"] = payload["undo_id"]
		}
		return out, nil
	case "teamup.delete_event":
		return map[string]any{"undoId": payload["undo_id"]}, nil
	}
	return payload, nil
}

func teamupCall(
	ctx context.Context,
	client *http.Client,
	baseURL, method, path string,
	query url.Values,
	body any,
	secret string,
) (map[string]any, error) {
	if method == "" {
		method = http.MethodGet
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var rawBody string
	headers := map[string]string{"accept": "application/json", "content-type": "application/json", "teamup-token": secret}
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Teamup request body is invalid.")
		}
		rawBody = string(encoded)
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Teamup Calendar")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(teamupStatusError(status, payload), secret)
	}
	return payload, nil
}

func teamupStatusError(status int, payload map[string]any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		message = "Teamup Calendar request failed with HTTP " + http.StatusText(status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func teamupEventBody(input map[string]any) map[string]any {
	return providers.ProviderCompactMap(map[string]any{
		"subcalendar_ids": input["subcalendarIds"],
		"start_dt":        input["startDateTime"],
		"end_dt":          input["endDateTime"],
		"all_day":         input["allDay"],
		"title":           input["title"],
		"location":        input["location"],
		"who":             input["who"],
		"notes":           input["notes"],
		"rrule":           input["recurrenceRule"],
	})
}

func teamupWritableFields(event map[string]any) map[string]any {
	out := map[string]any{}
	for _, key := range []string{"subcalendar_ids", "start_dt", "end_dt", "all_day", "title", "location", "who", "notes", "rrule"} {
		if value, ok := event[key]; ok && value != nil {
			out[key] = value
		}
	}
	return out
}
