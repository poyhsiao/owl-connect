package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const meetGeekDefaultBaseURL = "https://api.meetgeek.ai"

type meetGeekExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMeetGeekExecutor() *meetGeekExecutor {
	return &meetGeekExecutor{client: http.DefaultClient, baseURL: meetGeekDefaultBaseURL}
}

func (e *meetGeekExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "meet_geek.list_meetings", "meet_geek.list_team_meetings", "meet_geek.get_meeting",
		"meet_geek.get_summary", "meet_geek.get_transcript", "meet_geek.get_highlights",
		"meet_geek.get_insights", "meet_geek.list_teams":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MeetGeek", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL, err := e.meetGeekBaseURL(req.Input)
	if err != nil {
		return nil, err
	}

	call := func(path string, query url.Values) (map[string]any, error) {
		return meetGeekCall(ctx, e.client, baseURL, auth.HeaderValue, secret, path, query)
	}

	switch req.ActionID {
	case "meet_geek.list_meetings", "meet_geek.list_team_meetings":
		path := "/v1/meetings"
		if req.ActionID == "meet_geek.list_team_meetings" {
			teamID, ok, err := providers.ProviderOptionalInt(req.Input, "teamId")
			if err != nil || !ok || teamID <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "teamId must be a positive integer.")
			}
			path = "/v1/teams/" + strconv.Itoa(teamID) + "/meetings"
		}
		payload, err := call(path, meetGeekPaginationQuery(req.Input))
		if err != nil {
			return nil, err
		}
		meetings, err := meetGeekObjectArray(payload["meetings"], "meetings")
		if err != nil {
			return nil, err
		}
		pagination := map[string]any{}
		if value, ok := payload["pagination"].(map[string]any); ok {
			pagination = value
		}
		var nextCursor any
		for _, key := range []string{"next", "next_cursor", "cursor"} {
			if text, ok := pagination[key].(string); ok && text != "" {
				nextCursor = text
				break
			}
		}
		return map[string]any{"meetings": meetings, "pagination": pagination, "nextCursor": nextCursor}, nil

	case "meet_geek.get_meeting":
		meetingID, err := providers.ProviderInputString(req.Input, "meetingId")
		if err != nil {
			return nil, err
		}
		payload, err := call("/v1/meetings/"+providers.JSEncode(meetingID), nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"meeting": payload}, nil

	case "meet_geek.get_summary":
		meetingID, err := providers.ProviderInputString(req.Input, "meetingId")
		if err != nil {
			return nil, err
		}
		payload, err := call("/v1/meetings/"+providers.JSEncode(meetingID)+"/summary", nil)
		if err != nil {
			return nil, err
		}
		meetingIDOut, _ := payload["meeting_id"].(string)
		summary, _ := payload["summary"].(string)
		aiInsights, _ := payload["ai_insights"].(string)
		return map[string]any{"meetingId": meetingIDOut, "summary": summary, "aiInsights": aiInsights, "raw": payload}, nil

	case "meet_geek.get_transcript":
		meetingID, err := providers.ProviderInputString(req.Input, "meetingId")
		if err != nil {
			return nil, err
		}
		payload, err := call("/v1/meetings/"+providers.JSEncode(meetingID)+"/transcript", meetGeekPaginationQuery(req.Input))
		if err != nil {
			return nil, err
		}
		sentences, err := meetGeekObjectArray(payload["sentences"], "sentences")
		if err != nil {
			return nil, err
		}
		pagination := map[string]any{}
		if value, ok := payload["pagination"].(map[string]any); ok {
			pagination = value
		}
		var nextCursor any
		for _, key := range []string{"next", "next_cursor", "cursor"} {
			if text, ok := pagination[key].(string); ok && text != "" {
				nextCursor = text
				break
			}
		}
		return map[string]any{
			"meetingId":  payload["meeting_id"],
			"sentences":  sentences,
			"pagination": pagination,
			"nextCursor": nextCursor,
		}, nil

	case "meet_geek.get_highlights":
		meetingID, err := providers.ProviderInputString(req.Input, "meetingId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if t := providers.ProviderOptionalString(req.Input, "type"); t != "" {
			query.Set("type", t)
		}
		payload, err := call("/v1/meetings/"+providers.JSEncode(meetingID)+"/highlights", query)
		if err != nil {
			return nil, err
		}
		highlights, err := meetGeekObjectArray(payload["highlights"], "highlights")
		if err != nil {
			return nil, err
		}
		return map[string]any{"meetingId": payload["meeting_id"], "highlights": highlights}, nil

	case "meet_geek.get_insights":
		meetingID, err := providers.ProviderInputString(req.Input, "meetingId")
		if err != nil {
			return nil, err
		}
		payload, err := call("/v1/meetings/"+providers.JSEncode(meetingID)+"/insights", nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"insights": payload}, nil

	default:
		payload, err := call("/v1/teams", nil)
		if err != nil {
			return nil, err
		}
		shareAccess, err := meetGeekObjectArray(payload["share_access"], "share_access")
		if err != nil {
			return nil, err
		}
		viewAccess, err := meetGeekObjectArray(payload["view_access"], "view_access")
		if err != nil {
			return nil, err
		}
		return map[string]any{"shareAccess": shareAccess, "viewAccess": viewAccess}, nil
	}
}

func (e *meetGeekExecutor) meetGeekBaseURL(input map[string]any) (string, error) {
	if region := providers.ProviderOptionalString(input, "region"); region != "" {
		switch region {
		case "eu":
			return "https://api-eu.meetgeek.ai", nil
		case "us":
			return "https://api-us.meetgeek.ai", nil
		case "default":
			if e.baseURL != "" {
				return strings.TrimRight(e.baseURL, "/"), nil
			}
			return meetGeekDefaultBaseURL, nil
		default:
			return "", contract.Errorf(contract.ErrInvalidInput, "region must be default, eu, or us.")
		}
	}
	if e.baseURL != "" {
		return strings.TrimRight(e.baseURL, "/"), nil
	}
	return meetGeekDefaultBaseURL, nil
}

func meetGeekPaginationQuery(input map[string]any) url.Values {
	query := url.Values{}
	limit, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err == nil && ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
		query.Set("cursor", cursor)
	}
	return query
}

func meetGeekCall(ctx context.Context, client *http.Client, baseURL, authorization, secret, path string, query url.Values) (map[string]any, error) {
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": authorization},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		message := meetGeekErrorMessage(payload)
		if message == "" {
			message = "MeetGeek request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		object = map[string]any{}
	}
	return object, nil
}

func meetGeekErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func meetGeekObjectArray(value any, label string) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MeetGeek response did not include %s.", label)
	}
	for index, item := range array {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MeetGeek response %s item %d was not an object.", label, index)
		}
	}
	return array, nil
}
