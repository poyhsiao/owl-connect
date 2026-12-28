package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const vecteraTestCredentials = `{"apiKey":"vectera-secret"}`

func newVecteraTestExecutor(t *testing.T, handler http.HandlerFunc) *vecteraExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVecteraExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestVecteraActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, wantKey, response string
		input                                   map[string]any
	}{
		{action: "vectera.get_current_user", method: http.MethodGet, path: "/users/me", wantKey: "user", response: `{"id":"u1"}`},
		{action: "vectera.list_meeting_rooms", method: http.MethodGet, path: "/meetingRooms", wantKey: "meetingRooms", response: `[{"id":"r1"}]`,
			input: map[string]any{"page": 2, "include": []any{"owner"}}},
		{action: "vectera.get_meeting_room", method: http.MethodGet, path: "/meetingRooms/r1", wantKey: "meetingRoom", response: `{"id":"r1"}`,
			input: map[string]any{"meetingRoomId": "r1"}},
		{action: "vectera.create_meeting_room", method: http.MethodPost, path: "/meetingRooms", wantKey: "meetingRoom", response: `{"id":"r2"}`,
			input: map[string]any{"key": "demo"}},
		{action: "vectera.update_meeting_room", method: http.MethodPut, path: "/meetingRooms/r1", wantKey: "meetingRoom", response: `{"id":"r1"}`,
			input: map[string]any{"meetingRoomId": "r1", "key": "demo"}},
		{action: "vectera.get_meeting_room_settings", method: http.MethodGet, path: "/meetingRooms/r1/settings", wantKey: "settings", response: `{"presenterMode":true}`,
			input: map[string]any{"meetingRoomId": "r1"}},
		{action: "vectera.update_meeting_room_settings", method: http.MethodPut, path: "/meetingRooms/r1/settings", wantKey: "settings", response: `{"presenterMode":true}`,
			input: map[string]any{"meetingRoomId": "r1", "presenterMode": true}},
		{action: "vectera.create_meeting_room_permission", method: http.MethodPost, path: "/permissions", wantKey: "permission", response: `{"id":"p1"}`,
			input: map[string]any{"meetingRoomId": "r1", "email": "a@b.c"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVecteraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Token vectera-secret" {
					t.Errorf("Authorization = %q", got)
				}
				if tc.action == "vectera.list_meeting_rooms" {
					w.Header().Set("link", `<https://example.com/meetingRooms?page=3>; rel="next"`)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: vecteraTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
			if tc.action == "vectera.list_meeting_rooms" {
				pagination, ok := result["pagination"].(map[string]any)
				if !ok || pagination["next"] != "https://example.com/meetingRooms?page=3" {
					t.Fatalf("pagination = %#v", result["pagination"])
				}
			}
		})
	}
}

func TestVecteraValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVecteraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"invalid vectera-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectera.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectera.get_meeting_room", Credentials: vecteraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectera.create_meeting_room", Credentials: vecteraTestCredentials,
		Input: map[string]any{"key": "a", "preferredKey": "b"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectera.update_meeting_room", Credentials: vecteraTestCredentials,
		Input: map[string]any{"meetingRoomId": "r1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectera.unknown", Credentials: vecteraTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectera.get_current_user", Credentials: vecteraTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "vectera-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newVecteraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectera.get_current_user", Credentials: vecteraTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
