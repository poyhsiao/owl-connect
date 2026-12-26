package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func dailyTestExecutor(t *testing.T, handler http.HandlerFunc) *dailyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDailyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func dailyExecute(executor *dailyExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestDailyExecutorReadsAndRooms(t *testing.T) {
	t.Parallel()
	var requests []string
	var authorization, body string
	executor := dailyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		authorization = r.Header.Get("Authorization")
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		switch {
		case r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"deleted":true,"name":"room-1"}`)
		case r.URL.Path == "/meeting-tokens":
			_, _ = io.WriteString(w, `{"token":"mt-1"}`)
		case r.URL.Path == "/rooms" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"total_count":1,"data":[{"name":"room-1"}]}`)
		case r.URL.Path == "/":
			_, _ = io.WriteString(w, `{"domain_name":"example.daily.co"}`)
		default:
			_, _ = io.WriteString(w, `{"name":"room-1","privacy":"private"}`)
		}
	})
	credentials := `{"apiKey":"secret"}`

	out, err := dailyExecute(executor, "daily.get_domain_config", nil, credentials)
	if err != nil {
		t.Fatalf("domain: %v", err)
	}
	if out.(map[string]any)["domain"].(map[string]any)["domain_name"] != "example.daily.co" {
		t.Fatalf("output = %#v", out)
	}
	if _, err := dailyExecute(executor, "daily.list_rooms", map[string]any{"limit": float64(5)}, credentials); err != nil {
		t.Fatalf("list: %v", err)
	}
	if _, err := dailyExecute(executor, "daily.create_room", map[string]any{"name": "room-1", "privacy": "private"}, credentials); err != nil {
		t.Fatalf("create: %v", err)
	}
	if body != `{"name":"room-1","privacy":"private"}` {
		t.Fatalf("body = %s", body)
	}
	if _, err := dailyExecute(executor, "daily.get_room", map[string]any{"room_name": "room-1"}, credentials); err != nil {
		t.Fatalf("get: %v", err)
	}
	if _, err := dailyExecute(executor, "daily.update_room", map[string]any{"room_name": "room-1", "privacy": "public"}, credentials); err != nil {
		t.Fatalf("update: %v", err)
	}
	out, err = dailyExecute(executor, "daily.delete_room", map[string]any{"room_name": "room-1"}, credentials)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if out.(map[string]any)["deleted"] != true {
		t.Fatalf("output = %#v", out)
	}
	out, err = dailyExecute(executor, "daily.create_meeting_token", map[string]any{
		"properties": map[string]any{"room_name": "room-1"},
	}, credentials)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if out.(map[string]any)["token"] != "mt-1" {
		t.Fatalf("output = %#v", out)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	want := "GET /,GET /rooms?limit=5,POST /rooms,GET /rooms/room-1,POST /rooms/room-1,DELETE /rooms/room-1,POST /meeting-tokens"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestDailyExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := dailyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"daily.get_room", map[string]any{}},
		{"daily.get_room", map[string]any{"room_name": ".."}},
		{"daily.create_room", map[string]any{"privacy": "secret"}},
		{"daily.create_meeting_token", map[string]any{}},
		{"daily.list_rooms", map[string]any{"limit": "5"}},
		{"daily.unknown", nil},
	} {
		_, err := dailyExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "daily.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestDailyExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := dailyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := dailyExecute(executor, "daily.get_domain_config", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDailyExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"info":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"info":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"info":"invalid"}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := dailyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := dailyExecute(executor, "daily.get_domain_config", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
