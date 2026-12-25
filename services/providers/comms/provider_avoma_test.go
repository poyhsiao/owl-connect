package comms

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const avomaTestCredentials = `{"apiKey":"secret"}`

func newAvomaTestExecutor(t *testing.T, handler http.HandlerFunc) *avomaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAvomaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAvomaListMeetingsFilters(t *testing.T) {
	t.Parallel()

	var authorization string
	var query url.Values
	executor := newAvomaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization, query = r.Header.Get("Authorization"), r.URL.Query()
		if r.URL.Path != "/v1/meetings/" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"count":2,"next":"https://api.avoma.com/v1/meetings/?page=2","previous":null,"results":[{"uuid":"m1"},{"uuid":"m2"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "avoma.list_meetings",
		Input: map[string]any{
			"fromDate":               "2026-01-01T00:00:00Z",
			"toDate":                 "2026-02-01T00:00:00Z",
			"page":                   2,
			"pageSize":               50,
			"recordingDurationGte":   12.5,
			"isCall":                 true,
			"isInternal":             false,
			"attendeeEmails":         []any{" a@example.com ", "b@example.com", ""},
			"crmAccountIds":          []any{"crm-1"},
			"includeCrmAssociations": true,
			"order":                  "-start_at",
		},
		Credentials: avomaTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_meetings: %v", err)
	}
	if authorization != "Basic c2VjcmV0" {
		t.Fatalf("authorization = %q", authorization)
	}
	if query.Get("from_date") != "2026-01-01T00:00:00Z" || query.Get("to_date") != "2026-02-01T00:00:00Z" {
		t.Fatalf("date query = %#v", query)
	}
	if query.Get("page") != "2" || query.Get("page_size") != "50" || query.Get("recording_duration__gte") != "12.5" {
		t.Fatalf("pagination query = %#v", query)
	}
	if query.Get("is_call") != "true" || query.Get("is_internal") != "false" || query.Get("include_crm_associations") != "true" {
		t.Fatalf("boolean query = %#v", query)
	}
	if query.Get("attendee_emails") != "a@example.com,b@example.com" || query.Get("crm_account_ids") != "crm-1" {
		t.Fatalf("csv query = %#v", query)
	}
	if query.Get("o") != "-start_at" {
		t.Fatalf("order = %q", query.Get("o"))
	}
	payload := out.(map[string]any)
	if payload["count"] != int64(2) || payload["next"] == nil || payload["previous"] != nil {
		t.Fatalf("payload = %#v", payload)
	}
	if len(payload["meetings"].([]any)) != 2 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestAvomaReadActions(t *testing.T) {
	t.Parallel()

	var recordingQuery url.Values
	executor := newAvomaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/meetings/m1/":
			_, _ = io.WriteString(w, `{"uuid":"m1","subject":"Standup"}`)
		case "/v1/meetings/m1/insights/":
			_, _ = io.WriteString(w, `{"keywords":["go"]}`)
		case "/v1/transcriptions/":
			_, _ = io.WriteString(w, `{"count":1,"next":null,"previous":null,"results":[{"uuid":"t1"}]}`)
		case "/v1/transcriptions/t1/":
			_, _ = io.WriteString(w, `{"uuid":"t1","transcript":"hello"}`)
		case "/v1/recordings/":
			recordingQuery = r.URL.Query()
			_, _ = io.WriteString(w, `{"uuid":"r1","url":"https://cdn.example.com/r1.mp3"}`)
		case "/v1/recordings/r1/":
			_, _ = io.WriteString(w, `{"uuid":"r1"}`)
		case "/v1/users/":
			_, _ = io.WriteString(w, `[{"uuid":"u1"},{"uuid":"u2"}]`)
		case "/v1/users/u1/":
			_, _ = io.WriteString(w, `{"uuid":"u1","email":"u1@example.com"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"missing"}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		check  func(t *testing.T, out any)
	}{
		{"avoma.get_meeting", map[string]any{"meetingUuid": "m1", "includeCrmAssociations": true}, func(t *testing.T, out any) {
			if out.(map[string]any)["meeting"].(map[string]any)["subject"] != "Standup" {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"avoma.get_meeting_insights", map[string]any{"meetingUuid": "m1"}, func(t *testing.T, out any) {
			if out.(map[string]any)["insights"].(map[string]any)["keywords"] == nil {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"avoma.list_transcriptions", map[string]any{"fromDate": "2026-01-01T00:00:00Z", "toDate": "2026-02-01T00:00:00Z"}, func(t *testing.T, out any) {
			if len(out.(map[string]any)["transcriptions"].([]any)) != 1 {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"avoma.get_transcription", map[string]any{"transcriptionUuid": "t1"}, func(t *testing.T, out any) {
			if out.(map[string]any)["transcription"].(map[string]any)["transcript"] != "hello" {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"avoma.get_recording_for_meeting", map[string]any{"meetingUuid": "m1"}, func(t *testing.T, out any) {
			if out.(map[string]any)["status"] != http.StatusOK {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"avoma.get_recording", map[string]any{"recordingUuid": "r1"}, func(t *testing.T, out any) {
			if out.(map[string]any)["recording"].(map[string]any)["uuid"] != "r1" {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"avoma.list_users", nil, func(t *testing.T, out any) {
			if len(out.(map[string]any)["users"].([]any)) != 2 {
				t.Fatalf("out = %#v", out)
			}
		}},
		{"avoma.get_user", map[string]any{"userUuid": "u1"}, func(t *testing.T, out any) {
			if out.(map[string]any)["user"].(map[string]any)["email"] != "u1@example.com" {
				t.Fatalf("out = %#v", out)
			}
		}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Input:       tc.input,
			Credentials: avomaTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		tc.check(t, out)
	}
	if recordingQuery.Get("meeting_uuid") != "m1" {
		t.Fatalf("recording query = %#v", recordingQuery)
	}
}

func TestAvomaInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAvomaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, request := range []contract.ExecuteRequest{
		{ActionID: "avoma.list_meetings", Input: map[string]any{"toDate": "2026-01-01T00:00:00Z"}},
		{ActionID: "avoma.list_meetings", Input: map[string]any{"fromDate": "2026-01-01T00:00:00Z", "toDate": "2026-02-01T00:00:00Z", "pageSize": 1.5}},
		{ActionID: "avoma.get_meeting", Input: map[string]any{}},
		{ActionID: "avoma.get_recording", Input: map[string]any{}},
	} {
		request.Credentials = avomaTestCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "avoma.unknown", Credentials: avomaTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestAvomaUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"detail":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"bad request", http.StatusBadRequest, `{"detail":"bad uuid"}`, "provider_error", http.StatusBadRequest},
		{"not found", http.StatusNotFound, `{"detail":"missing"}`, "provider_error", http.StatusBadRequest},
		{"unauthorized", http.StatusUnauthorized, `{"detail":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newAvomaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "avoma.get_meeting",
				Input:       map[string]any{"meetingUuid": "m1"},
				Credentials: avomaTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}

	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
		body   string
	}{
		{"results not array", "avoma.list_meetings", map[string]any{"fromDate": "a", "toDate": "b"}, `{"count":1,"next":null,"previous":null,"results":{}}`},
		{"count not integer", "avoma.list_meetings", map[string]any{"fromDate": "a", "toDate": "b"}, `{"count":1.5,"next":null,"previous":null,"results":[]}`},
		{"next not string", "avoma.list_meetings", map[string]any{"fromDate": "a", "toDate": "b"}, `{"count":1,"next":1,"previous":null,"results":[]}`},
		{"users not array", "avoma.list_users", nil, `{"users":[]}`},
		{"meeting not object", "avoma.get_meeting", map[string]any{"meetingUuid": "m1"}, `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newAvomaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Input:       tc.input,
				Credentials: avomaTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestAvomaProxySendsBasicAuth(t *testing.T) {
	t.Parallel()

	var authorization string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewAvomaProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	if _, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method:      http.MethodGet,
		Path:        "/v1/users/",
		Credentials: avomaTestCredentials,
	}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if authorization != "Basic c2VjcmV0" {
		t.Fatalf("authorization = %q", authorization)
	}
}

func TestAvomaCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAvomaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "avoma.list_users",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
