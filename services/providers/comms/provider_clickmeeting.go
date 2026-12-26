package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const clickMeetingAPIBaseURL = "https://api.clickmeeting.com/v1"

// clickMeetingExecutor implements the ClickMeeting room, session, registration and
// recording actions.
type clickMeetingExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClickMeetingExecutor() *clickMeetingExecutor {
	return &clickMeetingExecutor{client: http.DefaultClient, baseURL: clickMeetingAPIBaseURL}
}

func (e *clickMeetingExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "clickmeeting.ping", "clickmeeting.list_conferences", "clickmeeting.create_conference",
		"clickmeeting.get_conference", "clickmeeting.update_conference", "clickmeeting.delete_conference",
		"clickmeeting.generate_access_tokens", "clickmeeting.list_access_tokens", "clickmeeting.list_sessions",
		"clickmeeting.get_session", "clickmeeting.list_session_attendees", "clickmeeting.list_registrations",
		"clickmeeting.register_participant", "clickmeeting.list_session_registrations",
		"clickmeeting.list_time_zones", "clickmeeting.list_phone_gateways", "clickmeeting.list_all_recordings",
		"clickmeeting.list_conference_recordings", "clickmeeting.list_chats":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ClickMeeting", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "clickmeeting.ping":
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/ping", nil, nil)
		if err != nil {
			return nil, err
		}
		return clickMeetingPing(payload)
	case "clickmeeting.list_conferences":
		status, err := providers.ProviderInputString(req.Input, "status")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			if page <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
			}
			query.Set("page", strconv.Itoa(page))
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/"+status, query, nil)
		if err != nil {
			return nil, err
		}
		conferences, err := clickMeetingRecords(payload, []string{"conferences", "conference", "rooms", "room"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"conferences": clickMeetingConferences(conferences)}, nil
	case "clickmeeting.create_conference":
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/conferences", nil, clickMeetingConferenceForm(req.Input, false))
		if err != nil {
			return nil, err
		}
		record, err := clickMeetingUnwrapRecord(payload, []string{"room", "conference"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"conference": clickMeetingConference(record)}, nil
	case "clickmeeting.get_conference":
		roomID, err := clickMeetingRoomID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/"+strconv.Itoa(roomID), nil, nil)
		if err != nil {
			return nil, err
		}
		record, err := clickMeetingUnwrapRecord(payload, []string{"conference", "room"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"conference": clickMeetingConference(record)}, nil
	case "clickmeeting.update_conference":
		roomID, err := clickMeetingRoomID(req.Input)
		if err != nil {
			return nil, err
		}
		form := clickMeetingConferenceForm(req.Input, true)
		if len(form) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one ClickMeeting room field is required for update.")
		}
		payload, err := e.request(ctx, auth, secret, http.MethodPut, "/conferences/"+strconv.Itoa(roomID), nil, form)
		if err != nil {
			return nil, err
		}
		record, err := clickMeetingUnwrapRecord(payload, []string{"conference", "room"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"conference": clickMeetingConference(record)}, nil
	case "clickmeeting.delete_conference":
		roomID, err := clickMeetingRoomID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodDelete, "/conferences/"+strconv.Itoa(roomID), nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": clickMeetingResult(payload)}, nil
	case "clickmeeting.generate_access_tokens":
		roomID, err := clickMeetingRoomID(req.Input)
		if err != nil {
			return nil, err
		}
		howMany, err := clickMeetingInputPositiveInteger(req.Input, "howMany")
		if err != nil {
			return nil, err
		}
		form := url.Values{"how_many": {strconv.Itoa(howMany)}}
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/conferences/"+strconv.Itoa(roomID)+"/tokens", nil, form)
		if err != nil {
			return nil, err
		}
		tokens, err := clickMeetingAccessTokens(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"accessTokens": tokens}, nil
	case "clickmeeting.list_access_tokens":
		roomID, err := clickMeetingRoomID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/"+strconv.Itoa(roomID)+"/tokens", nil, nil)
		if err != nil {
			return nil, err
		}
		tokens, err := clickMeetingAccessTokens(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"accessTokens": tokens}, nil
	case "clickmeeting.list_sessions":
		roomID, err := clickMeetingRoomID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/"+strconv.Itoa(roomID)+"/sessions", nil, nil)
		if err != nil {
			return nil, err
		}
		records, err := clickMeetingRecords(payload, []string{"sessions", "session"})
		if err != nil {
			return nil, err
		}
		sessions := make([]any, 0, len(records))
		for _, record := range records {
			session, err := clickMeetingSession(record)
			if err != nil {
				return nil, err
			}
			sessions = append(sessions, session)
		}
		return map[string]any{"sessions": sessions}, nil
	case "clickmeeting.get_session":
		roomID, sessionID, err := clickMeetingSessionIDs(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/"+strconv.Itoa(roomID)+"/sessions/"+strconv.Itoa(sessionID), nil, nil)
		if err != nil {
			return nil, err
		}
		record, err := clickMeetingUnwrapRecord(payload, []string{"session"})
		if err != nil {
			return nil, err
		}
		session, err := clickMeetingSession(record)
		if err != nil {
			return nil, err
		}
		return map[string]any{"session": session}, nil
	case "clickmeeting.list_session_attendees":
		roomID, sessionID, err := clickMeetingSessionIDs(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/"+strconv.Itoa(roomID)+"/sessions/"+strconv.Itoa(sessionID)+"/attendees", nil, nil)
		if err != nil {
			return nil, err
		}
		records, err := clickMeetingRecords(payload, []string{"attendees", "visitors"})
		if err != nil {
			return nil, err
		}
		attendees := make([]any, 0, len(records))
		for _, record := range records {
			attendees = append(attendees, clickMeetingAttendee(record))
		}
		return map[string]any{"attendees": attendees}, nil
	case "clickmeeting.list_registrations":
		roomID, err := clickMeetingRoomID(req.Input)
		if err != nil {
			return nil, err
		}
		status, err := providers.ProviderInputString(req.Input, "status")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/"+strconv.Itoa(roomID)+"/registrations/"+status, nil, nil)
		if err != nil {
			return nil, err
		}
		registrations, err := clickMeetingRegistrations(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"registrations": registrations}, nil
	case "clickmeeting.register_participant":
		roomID, err := clickMeetingRoomID(req.Input)
		if err != nil {
			return nil, err
		}
		form, err := clickMeetingRegistrationForm(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/conferences/"+strconv.Itoa(roomID)+"/registration", nil, form)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ClickMeeting registration response was not an object.")
		}
		out := map[string]any{"status": clickMeetingResult(payload)}
		if status := clickMeetingOptionalString(record["status"]); status != "" {
			out["status"] = status
		}
		if participantURL := clickMeetingOptionalString(record["url"]); participantURL != "" {
			out["url"] = participantURL
		}
		return out, nil
	case "clickmeeting.list_session_registrations":
		roomID, sessionID, err := clickMeetingSessionIDs(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/"+strconv.Itoa(roomID)+"/sessions/"+strconv.Itoa(sessionID)+"/registrations", nil, nil)
		if err != nil {
			return nil, err
		}
		registrations, err := clickMeetingRegistrations(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"registrations": registrations}, nil
	case "clickmeeting.list_time_zones":
		country := strings.ToUpper(providers.ProviderOptionalString(req.Input, "country"))
		path := "/time_zone_list"
		if country != "" {
			path += "/" + country
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, path, nil, nil)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ClickMeeting time zone response was not an array.")
		}
		zones := make([]string, 0, len(items))
		for _, item := range items {
			zones = append(zones, clickMeetingStringValue(item))
		}
		return map[string]any{"timeZones": zones}, nil
	case "clickmeeting.list_phone_gateways":
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/phone_gateways", nil, nil)
		if err != nil {
			return nil, err
		}
		records, err := clickMeetingRecords(payload, []string{"phone_gateways", "phoneGateways"})
		if err != nil {
			return nil, err
		}
		gateways := make([]any, 0, len(records))
		for _, record := range records {
			gateway := map[string]any{"raw": record}
			for field, key := range map[string]string{"code": "code", "location": "location", "value": "value"} {
				if value, ok := clickMeetingNullableString(record[key]); ok {
					gateway[field] = value
				}
			}
			if geo, ok := clickMeetingOptionalRecord(record["geo"]); ok {
				gateway["geo"] = geo
			}
			gateways = append(gateways, gateway)
		}
		return map[string]any{"phoneGateways": gateways}, nil
	case "clickmeeting.list_all_recordings":
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/recordings", nil, nil)
		if err != nil {
			return nil, err
		}
		recordings, err := clickMeetingRecordings(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"recordings": recordings}, nil
	case "clickmeeting.list_conference_recordings":
		roomID, err := clickMeetingRoomID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/conferences/"+strconv.Itoa(roomID)+"/recordings", nil, nil)
		if err != nil {
			return nil, err
		}
		recordings, err := clickMeetingRecordings(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"recordings": recordings}, nil
	default: // clickmeeting.list_chats
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/chats", nil, nil)
		if err != nil {
			return nil, err
		}
		records, err := clickMeetingRecords(payload, []string{"chats", "chat"})
		if err != nil {
			return nil, err
		}
		chats := make([]any, 0, len(records))
		for _, record := range records {
			chat := map[string]any{"raw": record}
			if value, ok := clickMeetingOptionalInt(record["id"]); ok {
				chat["id"] = value
			}
			for field, key := range map[string]string{"name": "name", "date": "date", "time": "time", "timezone": "timezone", "downloadLink": "download_link"} {
				if value, ok := clickMeetingNullableString(record[key]); ok {
					chat[field] = value
				}
			}
			chats = append(chats, chat)
		}
		return map[string]any{"chats": chats}, nil
	}
}

func (e *clickMeetingExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query, form url.Values) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if form != nil {
		call.Form = form
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := clickMeetingPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(clickMeetingErrorMessage(payload), secret))
	}

	return payload, nil
}

func clickMeetingPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil
	}

	return value
}

func clickMeetingErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "ClickMeeting request failed"
	}
	for _, key := range []string{"error", "message", "error_message", "response", "result"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	switch errors := record["errors"].(type) {
	case []any:
		parts := make([]string, 0, len(errors))
		for _, item := range errors {
			if text := clickMeetingStringValue(item); text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; ")
		}
	case map[string]any:
		parts := make([]string, 0, len(errors))
		for key, item := range errors {
			parts = append(parts, key+": "+clickMeetingStringValue(item))
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; ")
		}
	}

	return "ClickMeeting request failed"
}

func clickMeetingRoomID(input map[string]any) (int, error) {
	return clickMeetingInputPositiveInteger(input, "roomId")
}

func clickMeetingSessionIDs(input map[string]any) (int, int, error) {
	roomID, err := clickMeetingRoomID(input)
	if err != nil {
		return 0, 0, err
	}
	sessionID, err := clickMeetingInputPositiveInteger(input, "sessionId")

	return roomID, sessionID, err
}

func clickMeetingInputPositiveInteger(input map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return value, nil
}

// clickMeetingConferenceForm builds the room form. allowEmptyStrings preserves
// explicitly supplied empty strings for the clearable fields on update.
func clickMeetingConferenceForm(input map[string]any, allowEmptyStrings bool) url.Values {
	form := url.Values{}
	for inputKey, formKey := range map[string]string{
		"name":              "name",
		"roomType":          "room_type",
		"permanentRoom":     "permanent_room",
		"accessType":        "access_type",
		"customRoomUrlName": "custom_room_url_name",
		"lobbyEnabled":      "lobby_enabled",
		"startsAt":          "starts_at",
		"duration":          "duration",
		"timezone":          "timezone",
		"skinId":            "skin_id",
		"password":          "password",
		"status":            "status",
	} {
		clickMeetingAppendForm(form, formKey, input[inputKey])
	}
	clickMeetingAppendClearableString(form, "lobby_description", input["lobbyDescription"], allowEmptyStrings)
	clickMeetingAppendNestedForm(form, "registration", input["registration"], map[string]string{
		"enabled":  "enabled",
		"template": "template",
	})
	clickMeetingAppendNestedForm(form, "settings", input["settings"], map[string]string{
		"showOnPersonalPage":        "show_on_personal_page",
		"thankYouEmailsEnabled":     "thank_you_emails_enabled",
		"connectionTesterEnabled":   "connection_tester_enabled",
		"phonegatewayEnabled":       "phonegateway_enabled",
		"recorderAutostartEnabled":  "recorder_autostart_enabled",
		"roomInviteButtonEnabled":   "room_invite_button_enabled",
		"socialMediaSharingEnabled": "social_media_sharing_enabled",
		"connectionStatusEnabled":   "connection_status_enabled",
		"encryptionEnabled":         "encryption_enabled",
	})
	var thankYouPageURL any
	if settings, ok := clickMeetingOptionalRecord(input["settings"]); ok {
		thankYouPageURL = settings["thankYouPageUrl"]
	}
	clickMeetingAppendClearableString(form, "settings[thank_you_page_url]", thankYouPageURL, allowEmptyStrings)

	return form
}

func clickMeetingRegistrationForm(input map[string]any) (url.Values, error) {
	firstName, err := providers.ProviderInputString(input, "firstName")
	if err != nil {
		return nil, err
	}
	lastName, err := providers.ProviderInputString(input, "lastName")
	if err != nil {
		return nil, err
	}
	email, err := providers.ProviderInputString(input, "email")
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	form.Set("registration[1]", firstName)
	form.Set("registration[2]", lastName)
	form.Set("registration[3]", email)
	clickMeetingAppendForm(form, "registration[10]", input["company"])
	if confirmation, ok := clickMeetingOptionalRecord(input["confirmationEmail"]); ok {
		clickMeetingAppendForm(form, "confirmation_email[enabled]", confirmation["enabled"])
		clickMeetingAppendForm(form, "confirmation_email[lang]", confirmation["lang"])
	}

	return form, nil
}

func clickMeetingAppendNestedForm(form url.Values, key string, value any, childKeyByInputKey map[string]string) {
	record, ok := clickMeetingOptionalRecord(value)
	if !ok {
		return
	}
	for inputKey, formKey := range childKeyByInputKey {
		clickMeetingAppendForm(form, key+"["+formKey+"]", record[inputKey])
	}
}

func clickMeetingAppendClearableString(form url.Values, key string, value any, allowEmpty bool) {
	if allowEmpty {
		if text, ok := value.(string); ok {
			form.Set(key, text)
			return
		}
	}
	clickMeetingAppendForm(form, key, value)
}

func clickMeetingAppendForm(form url.Values, key string, value any) {
	if value == nil {
		return
	}
	switch typed := value.(type) {
	case string:
		if typed == "" {
			return
		}
		form.Set(key, typed)
	case bool:
		if typed {
			form.Set(key, "1")
		} else {
			form.Set(key, "0")
		}
	default:
		form.Set(key, clickMeetingStringValue(typed))
	}
}

func clickMeetingPing(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClickMeeting ping response must be an object.")
	}
	ping := clickMeetingOptionalString(record["ping"])
	if ping == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClickMeeting ping response did not include ping.")
	}

	return map[string]any{"ping": ping}, nil
}

func clickMeetingConferences(records []map[string]any) []any {
	out := make([]any, 0, len(records))
	for _, record := range records {
		out = append(out, clickMeetingConference(record))
	}

	return out
}

func clickMeetingConference(record map[string]any) map[string]any {
	out := map[string]any{"raw": record}
	if value, ok := clickMeetingOptionalInt(record["id"]); ok {
		out["id"] = value
	}
	for field, key := range map[string]string{
		"name": "name", "status": "status", "roomType": "room_type", "roomUrl": "room_url",
		"embedRoomUrl": "embed_room_url", "startsAt": "starts_at", "endsAt": "ends_at",
		"createdAt": "created_at", "updatedAt": "updated_at", "timezone": "timezone",
	} {
		if value, ok := clickMeetingNullableString(record[key]); ok {
			out[field] = value
		}
	}
	if value, ok := clickMeetingOptionalInt(record["access_type"]); ok {
		out["accessType"] = value
	}
	for field, key := range map[string]string{
		"permanentRoom": "permanent_room", "registrationEnabled": "registration_enabled",
	} {
		if value, ok := clickMeetingNullableBoolean(record[key]); ok {
			out[field] = value
		}
	}

	return out
}

func clickMeetingAccessTokens(payload any) ([]any, error) {
	records, err := clickMeetingRecords(payload, []string{"access_tokens", "tokens"})
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(records))
	for _, record := range records {
		token := map[string]any{"raw": record}
		for field, key := range map[string]string{
			"token": "token", "sentToEmail": "sent_to_email", "firstUseDate": "first_use_date",
		} {
			if value, ok := clickMeetingNullableString(record[key]); ok {
				token[field] = value
			}
		}
		out = append(out, token)
	}

	return out, nil
}

func clickMeetingSession(record map[string]any) (map[string]any, error) {
	out := map[string]any{"raw": record}
	if value, ok := clickMeetingOptionalInt(record["id"]); ok {
		out["id"] = value
	}
	for field, key := range map[string]string{"startDate": "start_date", "endDate": "end_date"} {
		if value, ok := clickMeetingNullableString(record[key]); ok {
			out[field] = value
		}
	}
	for field, key := range map[string]string{"maxVisitors": "max_visitors", "totalVisitors": "total_visitors"} {
		if value, ok := clickMeetingOptionalInt(record[key]); ok {
			out[field] = value
		}
	}
	if attendees, ok := record["attendees"].([]any); ok {
		normalized := make([]any, 0, len(attendees))
		for _, attendee := range attendees {
			item, ok := attendee.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "ClickMeeting record was not an object.")
			}
			normalized = append(normalized, clickMeetingAttendee(item))
		}
		out["attendees"] = normalized
	}

	return out, nil
}

func clickMeetingAttendee(record map[string]any) map[string]any {
	out := map[string]any{"raw": record}
	for field, key := range map[string]string{
		"uid": "uid", "email": "email", "nickname": "nickname", "role": "role",
		"rating": "rating", "ratingComment": "rating_comment",
	} {
		if value, ok := clickMeetingNullableString(record[key]); ok {
			out[field] = value
		}
	}

	return out
}

func clickMeetingRegistrations(payload any) ([]any, error) {
	records, err := clickMeetingRecords(payload, []string{"registrations", "registration"})
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(records))
	for _, record := range records {
		registration := map[string]any{"raw": record}
		for field, key := range map[string]string{"id": "id", "sessionId": "session_id"} {
			if value, ok := clickMeetingOptionalInt(record[key]); ok {
				registration[field] = value
			}
		}
		for field, key := range map[string]string{
			"email": "email", "visitorNickname": "visitor_nickname", "registrationDate": "registration_date",
			"registrationConfirmed": "registration_confirmed",
		} {
			if value, ok := clickMeetingNullableString(record[key]); ok {
				registration[field] = value
			}
		}
		if fields, ok := clickMeetingOptionalRecord(record["fields"]); ok {
			registration["fields"] = fields
		}
		out = append(out, registration)
	}

	return out, nil
}

func clickMeetingRecordings(payload any) ([]any, error) {
	records, err := clickMeetingRecords(payload, []string{"recordings", "recording"})
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(records))
	for _, record := range records {
		recording := map[string]any{"raw": record}
		for field, key := range map[string]string{
			"id": "id", "recordingDuration": "recording_duration", "conferenceId": "conference_id",
		} {
			if value, ok := clickMeetingOptionalInt(record[key]); ok {
				recording[field] = value
			}
		}
		for field, key := range map[string]string{
			"recordingUrl": "recording_url", "recorderStarted": "recorder_started",
			"recorderStartDate": "recorder_start_date", "recordingName": "recording_name",
		} {
			if value, ok := clickMeetingNullableString(record[key]); ok {
				recording[field] = value
			}
		}
		if value, ok := clickMeetingNullableScalarString(record["recording_file_size"]); ok {
			recording["recordingFileSize"] = value
		}
		out = append(out, recording)
	}

	return out, nil
}

func clickMeetingResult(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "OK"
	}
	for _, key := range []string{"result", "status", "response", "STATUS"} {
		if text := clickMeetingOptionalString(record[key]); text != "" {
			return text
		}
	}

	return "OK"
}

func clickMeetingUnwrapRecord(payload any, wrapperKeys []string) (map[string]any, error) {
	if items, ok := payload.([]any); ok {
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			for _, key := range wrapperKeys {
				if wrapped, ok := record[key].(map[string]any); ok {
					return wrapped, nil
				}
			}
			return record, nil
		}
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClickMeeting response was not an object.")
	}
	for _, key := range wrapperKeys {
		if wrapped, ok := record[key].(map[string]any); ok {
			return wrapped, nil
		}
	}

	return record, nil
}

func clickMeetingRecords(payload any, wrapperKeys []string) ([]map[string]any, error) {
	toRecords := func(items []any) ([]map[string]any, error) {
		records := make([]map[string]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "ClickMeeting record was not an object.")
			}
			records = append(records, record)
		}
		return records, nil
	}

	if items, ok := payload.([]any); ok {
		return toRecords(items)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClickMeeting response was not an array.")
	}
	for _, key := range wrapperKeys {
		if items, ok := record[key].([]any); ok {
			return toRecords(items)
		}
	}
	values := make([]map[string]any, 0, len(record))
	for _, value := range record {
		if nested, ok := value.(map[string]any); ok {
			values = append(values, nested)
		}
	}
	if len(values) > 0 {
		return values, nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "ClickMeeting response did not include records.")
}

func clickMeetingOptionalRecord(value any) (map[string]any, bool) {
	record, ok := value.(map[string]any)

	return record, ok
}

func clickMeetingOptionalInt(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	case int:
		return typed, true
	case string:
		if typed == "" {
			return 0, false
		}
		if parsed, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
			return parsed, true
		}
	}

	return 0, false
}

func clickMeetingOptionalString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func clickMeetingNullableString(value any) (any, bool) {
	if value == nil {
		return nil, true
	}
	if text, ok := value.(string); ok {
		return text, true
	}

	return nil, false
}

func clickMeetingNullableScalarString(value any) (any, bool) {
	if value == nil {
		return nil, true
	}
	switch typed := value.(type) {
	case string:
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	}

	return nil, false
}

func clickMeetingNullableBoolean(value any) (any, bool) {
	switch typed := value.(type) {
	case nil:
		return nil, true
	case bool:
		return typed, true
	case float64:
		if typed == 1 {
			return true, true
		}
		if typed == 0 {
			return false, true
		}
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "1", "true":
			return true, true
		case "0", "false":
			return false, true
		}
	}

	return nil, false
}

func clickMeetingStringValue(value any) string {
	if value == nil {
		return "null"
	}
	if text := providers.ProviderStringValue(value); text != "" {
		return text
	}

	return fmt.Sprint(value)
}

type clickMeetingProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewClickMeetingProxy() *clickMeetingProxy {
	return &clickMeetingProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "X-Api-Key", apiKey
		},
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json"}
		},
	}}
}

// Proxy forwards caller requests to the ClickMeeting API with X-Api-Key auth.
func (p *clickMeetingProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "ClickMeeting")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": clickMeetingAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ClickMeeting Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
