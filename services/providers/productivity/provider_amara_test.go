package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const amaraTestCredentials = `{"apiKey":"secret"}`

func amaraTestExecutor(t *testing.T, handler http.HandlerFunc) *amaraExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &amaraExecutor{client: server.Client(), baseURL: server.URL}
}

func amaraExecute(executor *amaraExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAmaraRequests(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "secret" {
			t.Errorf("%s %s sent api key %q", r.Method, r.URL.Path, r.Header.Get("x-api-key"))
		}
		path := r.URL.Path
		switch {
		case path == "/languages/":
			_, _ = io.WriteString(w, `{"languages":{"fr":"French","en":"English"}}`)
		case path == "/videos/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"meta":{"total_count":2,"offset":0,"limit":10,"next":"n","previous":null},"objects":[{"id":"v1","title":"T","all_urls":["u"]}]}`)
		case path == "/videos/" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"v2"}`)
		case path == "/videos/v1/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"v1"}`)
		case path == "/videos/v1/" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"id":"v1"}`)
		case path == "/videos/v1/activity/":
			_, _ = io.WriteString(w, `{"objects":[{"id":1,"type":2}]}`)
		case path == "/videos/v1/urls/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"objects":[{"id":5,"url":"https://x","primary":true}]}`)
		case path == "/videos/v1/urls/" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":6,"url":"https://y"}`)
		case path == "/videos/v1/urls/5/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":5,"url":"https://x","primary":true,"original":true}`)
		case path == "/videos/v1/urls/5/" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"id":5,"url":"https://x"}`)
		case path == "/videos/v1/urls/5/" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case path == "/videos/url/":
			_, _ = io.WriteString(w, `{"id":5,"url":"https://x"}`)
		case path == "/videos/v1/languages/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"objects":[{"language_code":"en","name":"English","published":true}]}`)
		case path == "/videos/v1/languages/" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"language_code":"en"}`)
		case path == "/videos/v1/languages/en/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"language_code":"en"}`)
		case path == "/videos/v1/languages/en/" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"language_code":"en"}`)
		case path == "/videos/v1/languages/en/subtitles/" && r.Method == http.MethodGet:
			if r.URL.Query().Get("format") == "json" {
				_, _ = io.WriteString(w, `[{"start":1,"end":2,"text":"hi"}]`)
			} else {
				_, _ = io.WriteString(w, "1\n00:00:01,000 --> 00:00:02,000\nhi\n")
			}
		case path == "/videos/v1/languages/en/subtitles/" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"version_no":1}`)
		case path == "/videos/v1/languages/en/actions/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"actions":[{"action":"a","label":"A","completed":true},{"action":"b","label":"B","completed":null}]}`)
		case path == "/videos/v1/languages/en/actions/" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"success":true,"message":"ok"}`)
		case path == "/videos/v1/languages/en/notes/" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"objects":[{"body":"n","created":"c","user":{"id":"u"}}]}`)
		case path == "/videos/v1/languages/en/notes/" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"body":"n","created":"c"}`)
		case path == "/activity/":
			_, _ = io.WriteString(w, `{"objects":[{"id":3,"type":"x"}]}`)
		case path == "/activity/7/":
			_, _ = io.WriteString(w, `{"id":7}`)
		case path == "/users/u1/":
			_, _ = io.WriteString(w, `{"id":"u1","username":"ada","full_name":"Ada","is_active":true}`)
		case path == "/users/u1/activity/":
			_, _ = io.WriteString(w, `{"objects":[{"id":4}]}`)
		case path == "/teams/":
			_, _ = io.WriteString(w, `{"objects":[{"slug":"t1","name":"Team"}]}`)
		case path == "/teams/t1/":
			_, _ = io.WriteString(w, `{"slug":"t1"}`)
		case path == "/teams/t1/languages/":
			_, _ = io.WriteString(w, `{"preferred":["en"],"blacklisted":[1]}`)
		case path == "/messages/":
			_, _ = io.WriteString(w, `{"success":false,"message":"queued"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, path)
		}
	})
	executor := &amaraExecutor{client: server.Client(), baseURL: server.URL}

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"amara.list_languages", nil},
		{"amara.list_available_languages", nil},
		{"amara.list_videos", map[string]any{"sort": "title", "archive": true, "offset": 0, "limit": 10}},
		{"amara.get_video", map[string]any{"videoId": "v1"}},
		{"amara.view_video_details", map[string]any{"videoId": "v1"}},
		{"amara.create_video", map[string]any{"videoUrl": "https://x", "title": "T", "metadata": map[string]any{"a": "b", "skip": 1}}},
		{"amara.update_video", map[string]any{"videoId": "v1", "title": "T2"}},
		{"amara.list_video_activity", map[string]any{"videoId": "v1", "limit": 5}},
		{"amara.list_video_urls", map[string]any{"videoId": "v1"}},
		{"amara.get_video_url", map[string]any{"videoId": "v1", "urlId": 5}},
		{"amara.add_video_url", map[string]any{"videoId": "v1", "url": "https://y", "primary": true}},
		{"amara.delete_video_url", map[string]any{"videoId": "v1", "urlId": 5}},
		{"amara.make_video_url_primary", map[string]any{"videoId": "v1", "urlId": 5, "primary": true}},
		{"amara.get_video_url_details", map[string]any{"url": "https://x"}},
		{"amara.list_subtitle_languages", map[string]any{"videoId": "v1"}},
		{"amara.create_subtitle_language", map[string]any{"videoId": "v1", "language": "en"}},
		{"amara.get_subtitle_language_details", map[string]any{"videoId": "v1", "languageCode": "en"}},
		{"amara.update_subtitle_language", map[string]any{"videoId": "v1", "languageCode": "en", "subtitlesComplete": true, "softLimitCpl": 42}},
		{"amara.fetch_subtitles_data", map[string]any{"videoId": "v1", "languageCode": "en"}},
		{"amara.fetch_subtitles_data", map[string]any{"videoId": "v1", "languageCode": "en", "format": "srt"}},
		{"amara.create_subtitles", map[string]any{"videoId": "v1", "languageCode": "en", "subFormat": "srt", "subtitles": "data", "metadata": map[string]any{"k": 1}}},
		{"amara.list_subtitle_actions", map[string]any{"videoId": "v1", "languageCode": "en"}},
		{"amara.perform_subtitle_action", map[string]any{"videoId": "v1", "languageCode": "en", "action": "publish"}},
		{"amara.list_subtitle_notes", map[string]any{"videoId": "v1", "languageCode": "en"}},
		{"amara.add_subtitle_note", map[string]any{"videoId": "v1", "languageCode": "en", "body": "note"}},
		{"amara.list_activity", map[string]any{"teamActivity": true, "type": 2}},
		{"amara.get_activity", map[string]any{"activityId": 7}},
		{"amara.get_user", map[string]any{"userIdentifier": "u1"}},
		{"amara.get_user_data", map[string]any{"identifier": "u1"}},
		{"amara.get_user_activity", map[string]any{"identifier": "u1"}},
		{"amara.list_teams", nil},
		{"amara.get_team_details", map[string]any{"slug": "t1"}},
		{"amara.get_team_languages", map[string]any{"slug": "t1"}},
		{"amara.send_message", map[string]any{"subject": "s", "content": "c", "user": "u1"}},
	} {
		if _, err := amaraExecute(executor, test.action, test.input, amaraTestCredentials); err != nil {
			t.Errorf("%s: %v", test.action, err)
		}
	}

	out, err := amaraExecute(executor, "amara.list_languages", nil, amaraTestCredentials)
	if err != nil {
		t.Fatalf("languages: %v", err)
	}
	languages := out.(map[string]any)["languages"].([]any)
	if len(languages) != 2 || languages[0].(map[string]any)["code"] != "en" || languages[1].(map[string]any)["code"] != "fr" {
		t.Fatalf("languages = %#v", languages)
	}

	out, err = amaraExecute(executor, "amara.list_videos", map[string]any{}, amaraTestCredentials)
	if err != nil {
		t.Fatalf("videos: %v", err)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["totalCount"] != float64(2) || pagination["next"] != "n" || pagination["previous"] != nil {
		t.Fatalf("pagination = %#v", pagination)
	}

	out, err = amaraExecute(executor, "amara.fetch_subtitles_data", map[string]any{"videoId": "v1", "languageCode": "en"}, amaraTestCredentials)
	if err != nil {
		t.Fatalf("subtitles json: %v", err)
	}
	segments := out.(map[string]any)["subtitles"].([]any)
	if segments[0].(map[string]any)["text"] != "hi" || segments[0].(map[string]any)["start"] != float64(1) {
		t.Fatalf("segments = %#v", segments)
	}

	out, err = amaraExecute(executor, "amara.fetch_subtitles_data", map[string]any{"videoId": "v1", "languageCode": "en", "format": "vtt"}, amaraTestCredentials)
	if err != nil {
		t.Fatalf("subtitles text: %v", err)
	}
	if !strings.HasPrefix(out.(map[string]any)["subtitlesText"].(string), "1\n") {
		t.Fatalf("subtitles text = %#v", out)
	}

	out, err = amaraExecute(executor, "amara.send_message", map[string]any{"subject": "s", "content": "c", "user": "u1"}, amaraTestCredentials)
	if err != nil {
		t.Fatalf("send message: %v", err)
	}
	if out.(map[string]any)["success"] != false || out.(map[string]any)["message"] != "queued" {
		t.Fatalf("send message = %#v", out)
	}

	out, err = amaraExecute(executor, "amara.get_team_languages", map[string]any{"slug": "t1"}, amaraTestCredentials)
	if err != nil {
		t.Fatalf("team languages: %v", err)
	}
	if len(out.(map[string]any)["blacklisted"].([]any)) != 1 || out.(map[string]any)["blacklisted"].([]any)[0] != "1" {
		t.Fatalf("team languages = %#v", out)
	}
}

func TestAmaraInvalidInput(t *testing.T) {
	t.Parallel()
	executor := amaraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"amara.get_video", map[string]any{}},
		{"amara.create_video", map[string]any{"title": "T"}},
		{"amara.get_video_url", map[string]any{"videoId": "v"}},
		{"amara.make_video_url_primary", map[string]any{"videoId": "v", "urlId": 1}},
		{"amara.get_video_url_details", map[string]any{}},
		{"amara.fetch_subtitles_data", map[string]any{"videoId": "v", "languageCode": "en", "format": "xml"}},
		{"amara.create_subtitles", map[string]any{"videoId": "v", "languageCode": "en", "subFormat": "srt"}},
		{"amara.create_subtitles", map[string]any{"videoId": "v", "languageCode": "en", "subFormat": "srt", "subtitles": "a", "subtitlesUrl": "https://x"}},
		{"amara.send_message", map[string]any{"subject": "s", "content": "c"}},
		{"amara.send_message", map[string]any{"subject": "s", "content": "c", "user": "u", "team": "t"}},
		{"amara.get_activity", map[string]any{}},
		{"amara.list_videos", map[string]any{"limit": 1.5}},
	} {
		_, err := amaraExecute(executor, test.action, test.input, amaraTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := amaraExecute(executor, "amara.unknown", nil, amaraTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAmaraRejectsPathSegments(t *testing.T) {
	t.Parallel()
	executor := amaraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid input must not reach the upstream: %s", r.URL.String())
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"amara.get_video", map[string]any{"videoId": "../teams/t1"}},
		{"amara.update_video", map[string]any{"videoId": "v1?foo=bar", "title": "T"}},
		{"amara.get_video_url", map[string]any{"videoId": "..", "urlId": 5}},
		{"amara.create_subtitle_language", map[string]any{"videoId": "v1/languages", "language": "en"}},
		{"amara.get_subtitle_language_details", map[string]any{"videoId": "v1", "languageCode": "../users/u1"}},
		{"amara.fetch_subtitles_data", map[string]any{"videoId": "v1", "languageCode": "en%2f.."}},
		{"amara.get_user", map[string]any{"userIdentifier": "../teams/t1"}},
		{"amara.get_user_data", map[string]any{"identifier": "u1?foo=bar"}},
		{"amara.get_team_details", map[string]any{"slug": ".."}},
		{"amara.get_team_languages", map[string]any{"slug": "t1#frag"}},
		{"amara.get_user_activity", map[string]any{"identifier": "u1\\.."}},
	} {
		_, err := amaraExecute(executor, test.action, test.input, amaraTestCredentials)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestAmaraUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"detail":"amara says no"}`)
	})
	executor := &amaraExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "provider_error"},
		{http.StatusNotFound, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := amaraExecute(executor, "amara.list_languages", nil, amaraTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAmaraCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := amaraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := amaraExecute(executor, "amara.list_languages", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAmaraInvalidResponses(t *testing.T) {
	t.Parallel()
	executor := amaraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"username":"ada"}`)
	})
	_, err := amaraExecute(executor, "amara.get_user", map[string]any{"userIdentifier": "u1"}, amaraTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
