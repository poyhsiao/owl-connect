package productivity

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const amaraBaseURL = "https://amara.org/api"

// amaraExecutor implements the Amara video, subtitle, activity, user, and team
// actions against the Amara REST API.
type amaraExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAmaraExecutor() *amaraExecutor {
	return &amaraExecutor{client: http.DefaultClient, baseURL: amaraBaseURL}
}

// amaraCall is one Amara request: path, optional query, optional JSON body, and
// how the response body should be read.
type amaraCall struct {
	method string
	path   string
	query  url.Values
	body   map[string]any
	text   bool
	empty  bool
}

func (e *amaraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Amara", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "amara.list_languages", "amara.list_available_languages":
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/languages/"})
		if err != nil {
			return nil, err
		}
		return amaraLanguages(payload), nil
	case "amara.list_videos":
		query := url.Values{}
		amaraSetString(query, "sort", input, "sort")
		amaraSetString(query, "team", input, "team")
		amaraSetString(query, "owner", input, "owner")
		amaraSetString(query, "project", input, "project")
		amaraSetString(query, "language", input, "language")
		amaraSetBool(query, "archive", input, "archive")
		amaraSetString(query, "video_id", input, "videoId")
		amaraSetString(query, "video_url", input, "videoUrl")
		if err := amaraSetInt(query, "offset", input, "offset"); err != nil {
			return nil, err
		}
		if err := amaraSetInt(query, "limit", input, "limit"); err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/", query: query})
		if err != nil {
			return nil, err
		}
		return amaraList(payload, "videos", amaraVideoSummary), nil
	case "amara.get_video", "amara.view_video_details":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/" + videoID + "/"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"video": payload}, nil
	case "amara.create_video":
		videoURL, err := amaraRequiredString(input, "videoUrl")
		if err != nil {
			return nil, err
		}
		title, err := amaraRequiredString(input, "title")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"video_url": videoURL, "title": title}
		amaraBodyString(body, "team", input, "team")
		amaraBodyString(body, "project", input, "project")
		if err := amaraBodyInt(body, "duration", input, "duration"); err != nil {
			return nil, err
		}
		if metadata, ok := amaraStringMap(input["metadata"]); ok {
			body["metadata"] = metadata
		}
		amaraBodyString(body, "thumbnail", input, "thumbnail")
		amaraBodyString(body, "description", input, "description")
		amaraBodyString(body, "primary_audio_language_code", input, "primaryAudioLanguageCode")
		payload, err := e.json(ctx, auth, secret, amaraCall{method: http.MethodPost, path: "/videos/", body: body})
		if err != nil {
			return nil, err
		}
		return map[string]any{"video": payload}, nil
	case "amara.update_video":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		amaraBodyString(body, "team", input, "team")
		amaraBodyString(body, "title", input, "title")
		amaraBodyString(body, "project", input, "project")
		if err := amaraBodyInt(body, "duration", input, "duration"); err != nil {
			return nil, err
		}
		if metadata, ok := amaraStringMap(input["metadata"]); ok {
			body["metadata"] = metadata
		}
		amaraBodyString(body, "thumbnail", input, "thumbnail")
		amaraBodyString(body, "description", input, "description")
		amaraBodyString(body, "primary_audio_language_code", input, "primaryAudioLanguageCode")
		payload, err := e.json(ctx, auth, secret, amaraCall{method: http.MethodPut, path: "/videos/" + videoID + "/", body: body})
		if err != nil {
			return nil, err
		}
		return map[string]any{"video": payload}, nil
	case "amara.list_video_activity":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if err := amaraSetInt(query, "offset", input, "offset"); err != nil {
			return nil, err
		}
		if err := amaraSetInt(query, "limit", input, "limit"); err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/" + videoID + "/activity/", query: query})
		if err != nil {
			return nil, err
		}
		return amaraList(payload, "activities", amaraActivity), nil
	case "amara.list_video_urls":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if err := amaraSetInt(query, "offset", input, "offset"); err != nil {
			return nil, err
		}
		if err := amaraSetInt(query, "limit", input, "limit"); err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/" + videoID + "/urls/", query: query})
		if err != nil {
			return nil, err
		}
		return amaraList(payload, "urls", amaraVideoURL), nil
	case "amara.get_video_url":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		urlID, err := amaraRequiredInt(input, "urlId")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/" + videoID + "/urls/" + strconv.Itoa(urlID) + "/"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"videoUrl": amaraVideoURL(amaraRecord(payload))}, nil
	case "amara.add_video_url":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		videoURL, err := amaraRequiredString(input, "url")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"url": videoURL}
		amaraBodyBool(body, "primary", input, "primary")
		payload, err := e.json(ctx, auth, secret, amaraCall{method: http.MethodPost, path: "/videos/" + videoID + "/urls/", body: body})
		if err != nil {
			return nil, err
		}
		return map[string]any{"videoUrl": amaraVideoURL(amaraRecord(payload))}, nil
	case "amara.delete_video_url":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		urlID, err := amaraRequiredInt(input, "urlId")
		if err != nil {
			return nil, err
		}
		if _, err := e.json(ctx, auth, secret, amaraCall{method: http.MethodDelete, path: "/videos/" + videoID + "/urls/" + strconv.Itoa(urlID) + "/", empty: true}); err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "message": "Video URL deleted successfully"}, nil
	case "amara.make_video_url_primary":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		urlID, err := amaraRequiredInt(input, "urlId")
		if err != nil {
			return nil, err
		}
		primary, ok := input["primary"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "primary is required.")
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{
			method: http.MethodPut,
			path:   "/videos/" + videoID + "/urls/" + strconv.Itoa(urlID) + "/",
			body:   map[string]any{"primary": primary},
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"videoUrl": amaraVideoURL(amaraRecord(payload))}, nil
	case "amara.get_video_url_details":
		videoURL, err := amaraRequiredString(input, "url")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/url/", query: url.Values{"url": {videoURL}}})
		if err != nil {
			return nil, err
		}
		return map[string]any{"videoUrl": payload}, nil
	case "amara.list_subtitle_languages":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/" + videoID + "/languages/"})
		if err != nil {
			return nil, err
		}
		return amaraList(payload, "languages", amaraSubtitleLanguage), nil
	case "amara.create_subtitle_language":
		videoID, err := amaraRequiredPathSegment(input, "videoId")
		if err != nil {
			return nil, err
		}
		language, err := amaraRequiredString(input, "language")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{
			method: http.MethodPost,
			path:   "/videos/" + videoID + "/languages/",
			body:   map[string]any{"language": language},
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"language": payload}, nil
	case "amara.get_subtitle_language_details":
		videoID, languageCode, err := amaraLanguagePath(input)
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/" + videoID + "/languages/" + languageCode + "/"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"language": payload}, nil
	case "amara.update_subtitle_language":
		videoID, languageCode, err := amaraLanguagePath(input)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if err := amaraBodyInt(body, "soft_limit_cpl", input, "softLimitCpl"); err != nil {
			return nil, err
		}
		if err := amaraBodyInt(body, "soft_limit_cps", input, "softLimitCps"); err != nil {
			return nil, err
		}
		if err := amaraBodyInt(body, "soft_limit_lines", input, "softLimitLines"); err != nil {
			return nil, err
		}
		amaraBodyBool(body, "subtitles_complete", input, "subtitlesComplete")
		if err := amaraBodyInt(body, "soft_limit_max_duration", input, "softLimitMaxDuration"); err != nil {
			return nil, err
		}
		if err := amaraBodyInt(body, "soft_limit_min_duration", input, "softLimitMinDuration"); err != nil {
			return nil, err
		}
		amaraBodyBool(body, "is_primary_audio_language", input, "isPrimaryAudioLanguage")
		payload, err := e.json(ctx, auth, secret, amaraCall{
			method: http.MethodPut,
			path:   "/videos/" + videoID + "/languages/" + languageCode + "/",
			body:   body,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"language": payload}, nil
	case "amara.fetch_subtitles_data":
		videoID, languageCode, err := amaraLanguagePath(input)
		if err != nil {
			return nil, err
		}
		format, ok := amaraOptionalString(input, "format")
		if !ok {
			format = "json"
		}
		if format != "json" && format != "srt" && format != "vtt" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "format must be one of json, srt, or vtt.")
		}
		path := "/videos/" + videoID + "/languages/" + languageCode + "/subtitles/"
		query := url.Values{"format": {format}}
		if format == "json" {
			payload, err := e.json(ctx, auth, secret, amaraCall{path: path, query: query})
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"videoId":   videoID,
				"language":  languageCode,
				"format":    format,
				"subtitles": amaraSubtitleSegments(payload),
			}, nil
		}
		text, err := e.text(ctx, auth, secret, amaraCall{path: path, query: query, text: true})
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"videoId":       videoID,
			"language":      languageCode,
			"format":        format,
			"subtitlesText": text,
		}, nil
	case "amara.create_subtitles":
		videoID, languageCode, err := amaraLanguagePath(input)
		if err != nil {
			return nil, err
		}
		subFormat, err := amaraRequiredString(input, "subFormat")
		if err != nil {
			return nil, err
		}
		subtitles, hasSubtitles := amaraOptionalString(input, "subtitles")
		subtitlesURL, hasSubtitlesURL := amaraOptionalString(input, "subtitlesUrl")
		if (btoi(hasSubtitles) + btoi(hasSubtitlesURL)) != 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of subtitles or subtitlesUrl is required.")
		}
		body := map[string]any{"sub_format": subFormat}
		if hasSubtitles {
			body["subtitles"] = subtitles
		}
		if hasSubtitlesURL {
			body["subtitles_url"] = subtitlesURL
		}
		amaraBodyString(body, "title", input, "title")
		amaraBodyString(body, "action", input, "action")
		if metadata, ok := input["metadata"].(map[string]any); ok {
			body["metadata"] = metadata
		}
		amaraBodyString(body, "description", input, "description")
		payload, err := e.json(ctx, auth, secret, amaraCall{
			method: http.MethodPost,
			path:   "/videos/" + videoID + "/languages/" + languageCode + "/subtitles/",
			body:   body,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"subtitleVersion": payload}, nil
	case "amara.list_subtitle_actions":
		videoID, languageCode, err := amaraLanguagePath(input)
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/" + videoID + "/languages/" + languageCode + "/actions/"})
		if err != nil {
			return nil, err
		}
		record := amaraRecord(payload)
		actions := make([]any, 0)
		if items, ok := record["actions"].([]any); ok {
			for _, item := range items {
				action := amaraRecord(item)
				entry := map[string]any{
					"action": providers.ProviderStringValue(action["action"]),
					"label":  providers.ProviderStringValue(action["label"]),
				}
				if completed, ok := action["completed"].(bool); ok {
					entry["completed"] = completed
				} else if value, exists := action["completed"]; exists && value == nil {
					entry["completed"] = nil
				}
				actions = append(actions, entry)
			}
		}
		return map[string]any{"actions": actions}, nil
	case "amara.perform_subtitle_action":
		videoID, languageCode, err := amaraLanguagePath(input)
		if err != nil {
			return nil, err
		}
		action, err := amaraRequiredString(input, "action")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{
			method: http.MethodPost,
			path:   "/videos/" + videoID + "/languages/" + languageCode + "/actions/",
			body:   map[string]any{"action": action},
		})
		if err != nil {
			return nil, err
		}
		record := amaraRecord(payload)
		success := true
		if value, ok := record["success"].(bool); ok {
			success = value
		}
		message, ok := amaraOptionalString(record, "message")
		if !ok {
			message = "Subtitle action completed"
		}
		return map[string]any{"success": success, "message": message}, nil
	case "amara.list_subtitle_notes":
		videoID, languageCode, err := amaraLanguagePath(input)
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/videos/" + videoID + "/languages/" + languageCode + "/notes/"})
		if err != nil {
			return nil, err
		}
		record := amaraRecord(payload)
		notes := make([]any, 0)
		if items, ok := record["objects"].([]any); ok {
			for _, item := range items {
				notes = append(notes, amaraSubtitleNote(amaraRecord(item)))
			}
		}
		return map[string]any{"notes": notes}, nil
	case "amara.add_subtitle_note":
		videoID, languageCode, err := amaraLanguagePath(input)
		if err != nil {
			return nil, err
		}
		bodyText, err := amaraRequiredString(input, "body")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{
			method: http.MethodPost,
			path:   "/videos/" + videoID + "/languages/" + languageCode + "/notes/",
			body:   map[string]any{"body": bodyText},
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"note": amaraSubtitleNote(amaraRecord(payload))}, nil
	case "amara.list_activity":
		query := url.Values{}
		amaraSetString(query, "team", input, "team")
		if err := amaraSetInt(query, "type", input, "type"); err != nil {
			return nil, err
		}
		amaraSetString(query, "after", input, "after")
		amaraSetString(query, "before", input, "before")
		if err := amaraSetInt(query, "limit", input, "limit"); err != nil {
			return nil, err
		}
		amaraSetString(query, "video", input, "video")
		if err := amaraSetInt(query, "offset", input, "offset"); err != nil {
			return nil, err
		}
		amaraSetString(query, "language", input, "language")
		amaraSetBool(query, "team_activity", input, "teamActivity")
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/activity/", query: query})
		if err != nil {
			return nil, err
		}
		return amaraList(payload, "activities", amaraActivity), nil
	case "amara.get_activity":
		activityID, err := amaraRequiredInt(input, "activityId")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/activity/" + strconv.Itoa(activityID) + "/"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"activity": payload}, nil
	case "amara.get_user":
		identifier, err := amaraRequiredPathSegment(input, "userIdentifier")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/users/" + identifier + "/"})
		if err != nil {
			return nil, err
		}
		record := amaraRecord(payload)
		if _, ok := amaraOptionalString(record, "id"); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "amara user payload is missing required fields")
		}
		if _, ok := amaraOptionalString(record, "username"); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "amara user payload is missing required fields")
		}
		return map[string]any{"user": amaraUser(record)}, nil
	case "amara.get_user_data":
		identifier, err := amaraRequiredPathSegment(input, "identifier")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/users/" + identifier + "/"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": payload}, nil
	case "amara.get_user_activity":
		identifier, err := amaraRequiredPathSegment(input, "identifier")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if err := amaraSetInt(query, "offset", input, "offset"); err != nil {
			return nil, err
		}
		if err := amaraSetInt(query, "limit", input, "limit"); err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/users/" + identifier + "/activity/", query: query})
		if err != nil {
			return nil, err
		}
		return amaraList(payload, "activities", amaraActivity), nil
	case "amara.list_teams":
		query := url.Values{}
		if err := amaraSetInt(query, "offset", input, "offset"); err != nil {
			return nil, err
		}
		if err := amaraSetInt(query, "limit", input, "limit"); err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/teams/", query: query})
		if err != nil {
			return nil, err
		}
		return amaraList(payload, "teams", amaraTeam), nil
	case "amara.get_team_details":
		slug, err := amaraRequiredPathSegment(input, "slug")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/teams/" + slug + "/"})
		if err != nil {
			return nil, err
		}
		return map[string]any{"team": payload}, nil
	case "amara.get_team_languages":
		slug, err := amaraRequiredPathSegment(input, "slug")
		if err != nil {
			return nil, err
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{path: "/teams/" + slug + "/languages/"})
		if err != nil {
			return nil, err
		}
		record := amaraRecord(payload)
		return map[string]any{
			"preferred":   amaraStringList(record["preferred"]),
			"blacklisted": amaraStringList(record["blacklisted"]),
		}, nil
	case "amara.send_message":
		user, hasUser := amaraOptionalString(input, "user")
		team, hasTeam := amaraOptionalString(input, "team")
		if (btoi(hasUser) + btoi(hasTeam)) != 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of user or team is required.")
		}
		subject, err := amaraRequiredString(input, "subject")
		if err != nil {
			return nil, err
		}
		content, err := amaraRequiredString(input, "content")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"subject": subject, "content": content}
		if hasUser {
			body["user"] = user
		}
		if hasTeam {
			body["team"] = team
		}
		payload, err := e.json(ctx, auth, secret, amaraCall{method: http.MethodPost, path: "/messages/", body: body})
		if err != nil {
			return nil, err
		}
		record := amaraRecord(payload)
		success := true
		if value, ok := record["success"].(bool); ok {
			success = value
		}
		message, ok := amaraOptionalString(record, "message")
		if !ok {
			message = "Message sent successfully"
		}
		return map[string]any{"success": success, "message": message}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *amaraExecutor) json(ctx context.Context, auth providers.APIKeyAuth, secret string, call amaraCall) (any, error) {
	raw, status, err := e.do(ctx, auth, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, amaraErrorMessage(raw, status, secret))
	}
	if call.empty || status == http.StatusNoContent {
		return nil, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return payload, nil
}

func (e *amaraExecutor) text(ctx context.Context, auth providers.APIKeyAuth, secret string, call amaraCall) (string, error) {
	raw, status, err := e.do(ctx, auth, call)
	if err != nil {
		return "", providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return "", providers.ProviderStatusError(status, amaraErrorMessage(raw, status, secret))
	}

	return string(raw), nil
}

func (e *amaraExecutor) do(ctx context.Context, auth providers.APIKeyAuth, call amaraCall) ([]byte, int, error) {
	method := call.method
	if method == "" {
		method = http.MethodGet
	}
	target := strings.TrimRight(e.baseURL, "/") + call.path
	if len(call.query) > 0 {
		target += "?" + call.query.Encode()
	}
	accept := "application/json"
	if call.text {
		accept = "text/plain, application/json"
	}
	request := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"accept": accept, auth.HeaderName: auth.HeaderValue},
	}
	if call.body != nil {
		request.Body = call.body
	}

	return providers.DoProviderCall(ctx, e.client, request)
}

func amaraErrorMessage(raw []byte, status int, secret string) string {
	message := ""
	if payload, err := providers.ProviderJSONValue(raw); err == nil {
		if record, ok := payload.(map[string]any); ok {
			for _, key := range []string{"detail", "description", "error"} {
				if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
					message = strings.TrimSpace(text)
					break
				}
			}
		}
	} else if text := strings.TrimSpace(string(raw)); text != "" {
		message = text
	}
	if message == "" {
		message = "amara request failed with " + strconv.Itoa(status)
	}

	return providers.ProviderRedactKey(message, secret)
}

func amaraLanguages(payload any) map[string]any {
	record := amaraRecord(payload)
	languages := make([]any, 0)
	entries, _ := record["languages"].(map[string]any)
	codes := make([]string, 0, len(entries))
	for code := range entries {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		languages = append(languages, map[string]any{"code": code, "name": providers.ProviderStringValue(entries[code])})
	}

	return map[string]any{"languages": languages}
}

// amaraList normalizes a paginated Amara response: objects plus meta.
func amaraList(payload any, outputKey string, normalize func(map[string]any) any) map[string]any {
	record := amaraRecord(payload)
	items := make([]any, 0)
	if objects, ok := record["objects"].([]any); ok {
		for _, item := range objects {
			if object, ok := item.(map[string]any); ok {
				items = append(items, normalize(object))
			}
		}
	}

	return map[string]any{outputKey: items, "pagination": amaraPagination(record)}
}

func amaraPagination(record map[string]any) map[string]any {
	meta, _ := record["meta"].(map[string]any)
	pagination := map[string]any{"next": nil, "previous": nil}
	for _, field := range []string{"total_count", "offset", "limit"} {
		if value, ok := meta[field].(float64); ok {
			pagination[amaraCamel(field)] = value
		}
	}
	if text, ok := amaraOptionalString(meta, "next"); ok {
		pagination["next"] = text
	}
	if text, ok := amaraOptionalString(meta, "previous"); ok {
		pagination["previous"] = text
	}

	return pagination
}

func amaraVideoSummary(video map[string]any) any {
	summary := map[string]any{"id": amaraStringOr(video["id"], "")}
	if text, ok := amaraOptionalString(video, "title"); ok {
		summary["title"] = text
	}
	summary["description"] = amaraNullableString(video["description"])
	summary["team"] = amaraTeamSlug(video["team"])
	summary["project"] = amaraNullableString(video["project"])
	summary["primaryAudioLanguageCode"] = amaraNullableString(video["primary_audio_language_code"])
	if value, ok := video["duration"].(float64); ok {
		summary["duration"] = value
	}
	if text, ok := amaraOptionalString(video, "created"); ok {
		summary["created"] = text
	}
	if values, ok := video["all_urls"].([]any); ok {
		summary["allUrls"] = amaraStringList(values)
	}

	return summary
}

func amaraUser(user map[string]any) any {
	normalized := map[string]any{
		"id":       amaraStringOr(user["id"], ""),
		"username": amaraStringOr(user["username"], ""),
		"fullName": amaraNullableString(user["full_name"]),
	}
	displayName, ok := amaraOptionalString(user, "display_name")
	if !ok {
		displayName, ok = amaraOptionalString(user, "full_name")
	}
	if !ok {
		displayName, ok = amaraOptionalString(user, "username")
	}
	if ok {
		normalized["displayName"] = displayName
	} else {
		normalized["displayName"] = nil
	}
	if value, ok := user["is_active"].(bool); ok {
		normalized["isActive"] = value
	}

	return normalized
}

func amaraTeam(team map[string]any) any {
	normalized := map[string]any{"slug": amaraStringOr(team["slug"], "")}
	if text, ok := amaraOptionalString(team, "name"); ok {
		normalized["name"] = text
	}
	normalized["description"] = amaraNullableString(team["description"])
	normalized["teamVisibility"] = amaraNullableString(team["team_visibility"])
	normalized["videoVisibility"] = amaraNullableString(team["video_visibility"])

	return normalized
}

func amaraActivity(activity map[string]any) any {
	normalized := map[string]any{}
	if value, ok := activity["id"].(float64); ok {
		normalized["id"] = value
	}
	if text, ok := amaraOptionalString(activity, "created"); ok {
		normalized["created"] = text
	}
	if text, ok := amaraOptionalString(activity, "date"); ok {
		normalized["date"] = text
	}
	if value, ok := activity["type"].(float64); ok {
		normalized["type"] = value
	} else {
		normalized["type"] = amaraStringOr(activity["type"], "")
	}
	normalized["typeName"] = amaraNullableString(activity["type_name"])
	normalized["video"] = amaraNullableString(activity["video"])
	normalized["language"] = amaraNullableString(activity["language"])

	return normalized
}

func amaraSubtitleLanguage(language map[string]any) any {
	normalized := map[string]any{
		"languageCode": amaraStringOr(language["language_code"], ""),
		"name":         amaraStringOr(language["name"], ""),
	}
	if value, ok := language["subtitle_count"].(float64); ok {
		normalized["subtitleCount"] = value
	}
	if value, ok := language["published"].(bool); ok {
		normalized["published"] = value
	}
	if value, ok := language["subtitles_complete"].(bool); ok {
		normalized["subtitlesComplete"] = value
	}
	if value, ok := language["is_primary_audio_language"].(bool); ok {
		normalized["isPrimaryAudioLanguage"] = value
	}

	return normalized
}

func amaraVideoURL(videoURL map[string]any) any {
	normalized := map[string]any{"url": amaraStringOr(videoURL["url"], ""), "primary": false}
	if value, ok := videoURL["id"].(float64); ok {
		normalized["id"] = value
	} else {
		normalized["id"] = float64(0)
	}
	if value, ok := videoURL["primary"].(bool); ok {
		normalized["primary"] = value
	}
	if value, ok := videoURL["original"].(bool); ok {
		normalized["original"] = value
	}
	if text, ok := amaraOptionalString(videoURL, "type"); ok {
		normalized["type"] = text
	}
	if text, ok := amaraOptionalString(videoURL, "resource_uri"); ok {
		normalized["resourceUri"] = text
	}

	return normalized
}

func amaraSubtitleNote(note map[string]any) any {
	user, _ := note["user"].(map[string]any)
	if user == nil {
		user = map[string]any{}
	}

	return map[string]any{
		"body":    amaraStringOr(note["body"], ""),
		"created": amaraStringOr(note["created"], ""),
		"user":    user,
	}
}

func amaraSubtitleSegments(payload any) []any {
	items, ok := payload.([]any)
	if !ok {
		return []any{}
	}
	segments := make([]any, 0, len(items))
	for _, item := range items {
		record, _ := item.(map[string]any)
		segment := map[string]any{"start": float64(0), "end": float64(0), "text": ""}
		if value, ok := record["start"].(float64); ok {
			segment["start"] = value
		}
		if value, ok := record["end"].(float64); ok {
			segment["end"] = value
		}
		if text, ok := amaraOptionalString(record, "text"); ok {
			segment["text"] = text
		}
		segments = append(segments, segment)
	}

	return segments
}

func amaraRecord(value any) map[string]any {
	record, _ := value.(map[string]any)

	return record
}

func amaraNullableString(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return nil
}

func amaraStringOr(value any, fallback string) string {
	if text, ok := value.(string); ok {
		return text
	}

	return fallback
}

func amaraTeamSlug(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	if record, ok := value.(map[string]any); ok {
		if text, ok := amaraOptionalString(record, "slug"); ok {
			return text
		}
	}

	return nil
}

func amaraStringList(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	output := make([]any, 0, len(items))
	for _, item := range items {
		output = append(output, providers.ProviderStringValue(item))
	}

	return output
}

func amaraCamel(value string) string {
	switch value {
	case "total_count":
		return "totalCount"
	default:
		return value
	}
}

func amaraOptionalString(input map[string]any, key string) (string, bool) {
	text, ok := input[key].(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)

	return text, text != ""
}

func amaraRequiredString(input map[string]any, key string) (string, error) {
	text, ok := amaraOptionalString(input, key)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}

	return text, nil
}

func amaraRequiredInt(input map[string]any, key string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}

	return value, nil
}

func amaraStringMap(value any) (map[string]any, bool) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	output := make(map[string]any)
	for key, child := range record {
		if text, ok := child.(string); ok {
			output[key] = text
		}
	}

	return output, true
}

func amaraSetString(query url.Values, name string, input map[string]any, key string) {
	if text, ok := amaraOptionalString(input, key); ok {
		query.Set(name, text)
	}
}

func amaraSetInt(query url.Values, name string, input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func amaraSetBool(query url.Values, name string, input map[string]any, key string) {
	if value, ok := input[key].(bool); ok {
		query.Set(name, strconv.FormatBool(value))
	}
}

func amaraBodyString(body map[string]any, name string, input map[string]any, key string) {
	if text, ok := amaraOptionalString(input, key); ok {
		body[name] = text
	}
}

func amaraBodyInt(body map[string]any, name string, input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil {
		return err
	}
	if ok {
		body[name] = value
	}

	return nil
}

func amaraBodyBool(body map[string]any, name string, input map[string]any, key string) {
	if value, ok := input[key].(bool); ok {
		body[name] = value
	}
}

func amaraRequiredPathSegment(input map[string]any, key string) (string, error) {
	value, err := amaraRequiredString(input, key)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." || strings.ContainsAny(value, "/\\?#%") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must not contain path separators or reserved characters.", key)
	}

	return url.PathEscape(value), nil
}

func amaraLanguagePath(input map[string]any) (string, string, error) {
	videoID, err := amaraRequiredPathSegment(input, "videoId")
	if err != nil {
		return "", "", err
	}
	languageCode, err := amaraRequiredPathSegment(input, "languageCode")
	if err != nil {
		return "", "", err
	}

	return videoID, languageCode, nil
}

func btoi(value bool) int {
	if value {
		return 1
	}

	return 0
}
