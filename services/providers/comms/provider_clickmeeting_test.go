package comms

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const clickMeetingTestCredentials = `{"apiKey":"secret"}`

func newClickMeetingTestExecutor(t *testing.T, handler http.HandlerFunc) *clickMeetingExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewClickMeetingExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestClickMeetingActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	forms := map[string]url.Values{}
	executor := newClickMeetingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("X-Api-Key")
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			_ = r.ParseForm()
			forms[r.Method+" "+r.URL.Path] = r.PostForm
		}
		switch r.URL.Path {
		case "/ping":
			_, _ = io.WriteString(w, `{"ping":"pong"}`)
		case "/conferences/active":
			if r.URL.Query().Get("page") != "2" {
				t.Errorf("page = %q", r.URL.Query().Get("page"))
			}
			_, _ = io.WriteString(w, `{"conferences":[{"id":1,"name":"Room","permanent_room":1}]}`)
		case "/conferences":
			_, _ = io.WriteString(w, `{"room":{"id":5,"name":"New"}}`)
		case "/conferences/5":
			if r.Method == http.MethodDelete {
				_, _ = io.WriteString(w, `{"result":"deleted"}`)
				return
			}
			if r.Method == http.MethodPut {
				_, _ = io.WriteString(w, `{"conference":{"id":5,"status":"active"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":5,"name":"Room"}`)
		case "/conferences/5/tokens":
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"access_tokens":[{"token":"t1"}]}`)
				return
			}
			_, _ = io.WriteString(w, `[{"token":"t2","sent_to_email":"a@example.com"}]`)
		case "/conferences/5/sessions":
			_, _ = io.WriteString(w, `{"sessions":[{"id":1,"total_visitors":4}]}`)
		case "/conferences/5/sessions/2":
			_, _ = io.WriteString(w, `{"session":{"id":2,"attendees":[{"uid":"u1","rating":"5"}]}}`)
		case "/conferences/5/sessions/2/attendees":
			_, _ = io.WriteString(w, `{"attendees":[{"uid":"u1","email":"a@example.com"}]}`)
		case "/conferences/5/registrations/all":
			_, _ = io.WriteString(w, `{"registrations":[{"id":3,"session_id":2,"fields":{"company":"Acme"}}]}`)
		case "/conferences/5/registration":
			_, _ = io.WriteString(w, `{"status":"registered","url":"https://room.example.com"}`)
		case "/conferences/5/sessions/2/registrations":
			_, _ = io.WriteString(w, `[{"id":4,"email":"b@example.com"}]`)
		case "/time_zone_list/US":
			_, _ = io.WriteString(w, `["America/New_York","America/Chicago"]`)
		case "/time_zone_list":
			_, _ = io.WriteString(w, `["UTC"]`)
		case "/phone_gateways":
			_, _ = io.WriteString(w, `{"phone_gateways":[{"code":"+1","location":"US","geo":{"country":"US"}}]}`)
		case "/conferences/recordings":
			_, _ = io.WriteString(w, `{"recordings":[{"id":1,"recording_file_size":123}]}`)
		case "/conferences/5/recordings":
			_, _ = io.WriteString(w, `[{"id":2,"recording_url":"https://cdn.example.com/r.mp4"}]`)
		case "/chats":
			_, _ = io.WriteString(w, `{"chats":[{"id":1,"download_link":"https://cdn.example.com/chat.zip"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"missing"}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		check  func(t *testing.T, out any)
	}{
		{"clickmeeting.ping", nil, func(t *testing.T, out any) {
			if out.(map[string]any)["ping"] != "pong" {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"clickmeeting.list_conferences", map[string]any{"status": "active", "page": 2}, func(t *testing.T, out any) {
			conference := out.(map[string]any)["conferences"].([]any)[0].(map[string]any)
			if conference["id"] != 1 || conference["permanentRoom"] != true {
				t.Fatalf("conference = %#v", conference)
			}
		}},
		{"clickmeeting.create_conference", map[string]any{"name": "New", "roomType": "webinar", "permanentRoom": true, "registration": map[string]any{"enabled": true}, "settings": map[string]any{"lobbyEnabled": false, "thankYouPageUrl": "https://thanks"}}, func(t *testing.T, out any) {
			if out.(map[string]any)["conference"].(map[string]any)["id"] != 5 {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"clickmeeting.get_conference", map[string]any{"roomId": 5}, nil},
		{"clickmeeting.update_conference", map[string]any{"roomId": 5, "status": "active", "name": "Renamed"}, func(t *testing.T, out any) {
			if out.(map[string]any)["conference"].(map[string]any)["status"] != "active" {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"clickmeeting.delete_conference", map[string]any{"roomId": 5}, func(t *testing.T, out any) {
			if out.(map[string]any)["result"] != "deleted" {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"clickmeeting.generate_access_tokens", map[string]any{"roomId": 5, "howMany": 3}, nil},
		{"clickmeeting.list_access_tokens", map[string]any{"roomId": 5}, func(t *testing.T, out any) {
			if out.(map[string]any)["accessTokens"].([]any)[0].(map[string]any)["token"] != "t2" {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"clickmeeting.list_sessions", map[string]any{"roomId": 5}, nil},
		{"clickmeeting.get_session", map[string]any{"roomId": 5, "sessionId": 2}, func(t *testing.T, out any) {
			session := out.(map[string]any)["session"].(map[string]any)
			if len(session["attendees"].([]any)) != 1 {
				t.Fatalf("session = %#v", session)
			}
		}},
		{"clickmeeting.list_session_attendees", map[string]any{"roomId": 5, "sessionId": 2}, nil},
		{"clickmeeting.list_registrations", map[string]any{"roomId": 5, "status": "all"}, func(t *testing.T, out any) {
			registration := out.(map[string]any)["registrations"].([]any)[0].(map[string]any)
			if registration["fields"].(map[string]any)["company"] != "Acme" {
				t.Fatalf("registration = %#v", registration)
			}
		}},
		{"clickmeeting.register_participant", map[string]any{"roomId": 5, "firstName": "Ada", "lastName": "Lovelace", "email": "ada@example.com", "company": "Acme", "confirmationEmail": map[string]any{"enabled": true, "lang": "en"}}, func(t *testing.T, out any) {
			result := out.(map[string]any)
			if result["status"] != "registered" || result["url"] != "https://room.example.com" {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"clickmeeting.list_session_registrations", map[string]any{"roomId": 5, "sessionId": 2}, nil},
		{"clickmeeting.list_time_zones", map[string]any{"country": "us"}, func(t *testing.T, out any) {
			if len(out.(map[string]any)["timeZones"].([]string)) != 2 {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"clickmeeting.list_time_zones", nil, nil},
		{"clickmeeting.list_phone_gateways", nil, func(t *testing.T, out any) {
			gateway := out.(map[string]any)["phoneGateways"].([]any)[0].(map[string]any)
			if gateway["code"] != "+1" || gateway["geo"].(map[string]any)["country"] != "US" {
				t.Fatalf("gateway = %#v", gateway)
			}
		}},
		{"clickmeeting.list_all_recordings", nil, func(t *testing.T, out any) {
			recording := out.(map[string]any)["recordings"].([]any)[0].(map[string]any)
			if recording["recordingFileSize"] != "123" {
				t.Fatalf("recording = %#v", recording)
			}
		}},
		{"clickmeeting.list_conference_recordings", map[string]any{"roomId": 5}, nil},
		{"clickmeeting.list_chats", nil, func(t *testing.T, out any) {
			chat := out.(map[string]any)["chats"].([]any)[0].(map[string]any)
			if chat["downloadLink"] != "https://cdn.example.com/chat.zip" {
				t.Fatalf("chat = %#v", chat)
			}
		}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: clickMeetingTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if tc.check != nil {
			tc.check(t, out)
		}
	}
	if apiKey != "secret" {
		t.Fatalf("X-Api-Key = %q", apiKey)
	}
	if forms["POST /conferences"].Get("room_type") != "webinar" || forms["POST /conferences"].Get("permanent_room") != "1" {
		t.Fatalf("create form = %#v", forms["POST /conferences"])
	}
	if forms["POST /conferences"].Get("registration[enabled]") != "1" || forms["POST /conferences"].Get("settings[thank_you_page_url]") != "https://thanks" {
		t.Fatalf("nested form = %#v", forms["POST /conferences"])
	}
	if forms["PUT /conferences/5"].Get("status") != "active" || forms["PUT /conferences/5"].Get("name") != "Renamed" {
		t.Fatalf("update form = %#v", forms["PUT /conferences/5"])
	}
	if forms["POST /conferences/5/tokens"].Get("how_many") != "3" {
		t.Fatalf("token form = %#v", forms["POST /conferences/5/tokens"])
	}
	registrationForm := forms["POST /conferences/5/registration"]
	if registrationForm.Get("registration[1]") != "Ada" || registrationForm.Get("registration[3]") != "ada@example.com" || registrationForm.Get("confirmation_email[lang]") != "en" {
		t.Fatalf("registration form = %#v", registrationForm)
	}
}

func TestClickMeetingUpdateClearableFields(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
		check  func(t *testing.T, form url.Values)
	}{
		{"update clears empty strings", "clickmeeting.update_conference", map[string]any{
			"roomId": 5, "lobbyDescription": "", "settings": map[string]any{"thankYouPageUrl": ""},
		}, func(t *testing.T, form url.Values) {
			for _, key := range []string{"lobby_description", "settings[thank_you_page_url]"} {
				if values, ok := form[key]; !ok || len(values) != 1 || values[0] != "" {
					t.Fatalf("cleared form %q = %#v", key, form[key])
				}
			}
		}},
		{"update omits absent fields", "clickmeeting.update_conference", map[string]any{
			"roomId": 5, "name": "Room",
		}, func(t *testing.T, form url.Values) {
			for _, key := range []string{"lobby_description", "settings[thank_you_page_url]"} {
				if _, ok := form[key]; ok {
					t.Fatalf("omitted field %q was sent: %#v", key, form[key])
				}
			}
		}},
		{"create omits empty strings", "clickmeeting.create_conference", map[string]any{
			"name": "Room", "lobbyDescription": "", "settings": map[string]any{"thankYouPageUrl": ""},
		}, func(t *testing.T, form url.Values) {
			for _, key := range []string{"lobby_description", "settings[thank_you_page_url]"} {
				if _, ok := form[key]; ok {
					t.Fatalf("empty field %q was sent: %#v", key, form[key])
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var form url.Values
			executor := newClickMeetingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				form = r.PostForm
				_, _ = io.WriteString(w, `{"conference":{"id":5}}`)
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: clickMeetingTestCredentials,
			}); err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			tc.check(t, form)
		})
	}
}

func TestClickMeetingInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newClickMeetingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "clickmeeting.list_conferences"},
		{ActionID: "clickmeeting.get_conference", Input: map[string]any{"roomId": 0}},
		{ActionID: "clickmeeting.update_conference", Input: map[string]any{"roomId": 5}},
		{ActionID: "clickmeeting.generate_access_tokens", Input: map[string]any{"roomId": 5, "howMany": 0}},
		{ActionID: "clickmeeting.get_session", Input: map[string]any{"roomId": 5}},
		{ActionID: "clickmeeting.list_registrations", Input: map[string]any{"roomId": 5}},
		{ActionID: "clickmeeting.register_participant", Input: map[string]any{"roomId": 5, "firstName": "Ada", "lastName": "L"}},
	} {
		request.Credentials = clickMeetingTestCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "clickmeeting.unknown", Credentials: clickMeetingTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestClickMeetingUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"error":"bad"}`, "provider_error", http.StatusBadRequest},
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{"missing ping", http.StatusOK, `{}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newClickMeetingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "clickmeeting.ping", Credentials: clickMeetingTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestClickMeetingCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newClickMeetingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "clickmeeting.ping", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := NewClickMeetingProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/ping", Credentials: "not json"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
