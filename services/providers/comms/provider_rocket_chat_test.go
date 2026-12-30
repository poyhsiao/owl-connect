package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func rocketChatTestExecutor(server *httptest.Server) *rocketChatExecutor {
	return &rocketChatExecutor{client: server.Client()}
}

func TestRocketChatNormalizesBaseURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		value   string
		private bool
		want    string
		wantAPI string
		wantErr bool
	}{
		{name: "cloud", value: "https://93.184.216.34", want: "https://93.184.216.34", wantAPI: "https://93.184.216.34/api/v1"},
		{name: "trailing slash", value: "https://93.184.216.34/", want: "https://93.184.216.34", wantAPI: "https://93.184.216.34/api/v1"},
		{name: "already api", value: "https://93.184.216.34/api/v1/", want: "https://93.184.216.34", wantAPI: "https://93.184.216.34/api/v1"},
		{name: "custom path", value: "https://93.184.216.34/workspace/", want: "https://93.184.216.34/workspace", wantAPI: "https://93.184.216.34/workspace/api/v1"},
		{name: "query and fragment stripped", value: "https://93.184.216.34?x=1#top", want: "https://93.184.216.34", wantAPI: "https://93.184.216.34/api/v1"},
		{name: "http blocked", value: "http://chat.example.com", wantErr: true},
		{name: "http allowed", value: "http://127.0.0.1:3000", private: true, want: "http://127.0.0.1:3000", wantAPI: "http://127.0.0.1:3000/api/v1"},
		{name: "credentials", value: "https://user:pass@chat.example.com", wantErr: true},
		{name: "private blocked", value: "https://127.0.0.1", wantErr: true},
		{name: "loopback hostname blocked", value: "https://localhost", wantErr: true},
		{name: "private allowed", value: "https://127.0.0.1", private: true, want: "https://127.0.0.1", wantAPI: "https://127.0.0.1/api/v1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			executor := &rocketChatExecutor{}
			ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: tt.private})
			base, api, err := executor.normalizeBaseURL(ctx, tt.value)
			if tt.wantErr {
				providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
				return
			}
			if err != nil {
				t.Fatalf("normalizeBaseURL() = %v", err)
			}
			if base != tt.want || api != tt.wantAPI {
				t.Fatalf("normalized = %q, %q, want %q, %q", base, api, tt.want, tt.wantAPI)
			}
		})
	}
}

func TestRocketChatActions(t *testing.T) {
	t.Parallel()
	type capturedRequest struct {
		method string
		path   string
		query  url.Values
		header http.Header
		body   string
	}
	var captured capturedRequest
	response := `{"success":true}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		captured = capturedRequest{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.Query(),
			header: r.Header.Clone(),
			body:   string(raw),
		}
		_, _ = io.WriteString(w, response)
	})
	executor := rocketChatTestExecutor(server)
	credentials := `{"baseUrl":"` + server.URL + `","userId":"u1","authToken":"token"}`

	tests := []struct {
		name        string
		actionID    string
		input       map[string]any
		response    string
		wantMethod  string
		wantPath    string
		wantQuery   url.Values
		wantBody    map[string]any
		wantProfile bool
	}{
		{
			name:       "get me",
			actionID:   "rocket_chat.get_me",
			input:      map[string]any{},
			response:   `{"_id":"u1","username":"kim"}`,
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/me",
			wantQuery:  url.Values{},
		},
		{
			name:       "list rooms",
			actionID:   "rocket_chat.list_rooms",
			input:      map[string]any{"updatedSince": "2026-01-02T03:04:05Z"},
			response:   `{"update":[],"remove":[],"success":true}`,
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/rooms.get",
			wantQuery:  url.Values{"updatedSince": {"2026-01-02T03:04:05Z"}},
		},
		{
			name:       "get room",
			actionID:   "rocket_chat.get_room",
			input:      map[string]any{"roomId": "r1", "fields": map[string]any{"name": float64(1)}},
			response:   `{"room":{"_id":"r1"},"success":true}`,
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/rooms.info",
			wantQuery:  url.Values{"roomId": {"r1"}, "fields": {`{"name":1}`}},
		},
		{
			name:     "list channel messages",
			actionID: "rocket_chat.list_channel_messages",
			input: map[string]any{
				"roomId":     "r1",
				"count":      float64(10),
				"offset":     float64(2),
				"sort":       map[string]any{"ts": float64(-1)},
				"mentionIds": []any{"u1"},
				"starredIds": []any{"u2"},
				"pinned":     false,
			},
			response:   `{"messages":[],"count":0,"offset":0,"total":0,"success":true}`,
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/channels.messages",
			wantQuery: url.Values{
				"roomId":     {"r1"},
				"count":      {"10"},
				"offset":     {"2"},
				"sort":       {`{"ts":-1}`},
				"mentionIds": {`["u1"]`},
				"starredIds": {`["u2"]`},
				"pinned":     {"false"},
			},
		},
		{
			name:       "get message",
			actionID:   "rocket_chat.get_message",
			input:      map[string]any{"msgId": "m1"},
			response:   `{"message":{"_id":"m1","rid":"r1","msg":"hi"},"success":true}`,
			wantMethod: http.MethodGet,
			wantPath:   "/api/v1/chat.getMessage",
			wantQuery:  url.Values{"msgId": {"m1"}},
		},
		{
			name:     "post message",
			actionID: "rocket_chat.post_message",
			input: map[string]any{
				"roomId":      "r1",
				"text":        "hello",
				"parseUrls":   false,
				"attachments": []any{map[string]any{"title": "t"}},
			},
			response:   `{"message":{"_id":"m1","rid":"r1","msg":"hello"},"success":true}`,
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/chat.postMessage",
			wantQuery:  url.Values{},
			wantBody: map[string]any{
				"roomId":      "r1",
				"text":        "hello",
				"parseUrls":   false,
				"attachments": []any{map[string]any{"title": "t"}},
			},
		},
		{
			name:       "update message",
			actionID:   "rocket_chat.update_message",
			input:      map[string]any{"roomId": "r1", "msgId": "m1", "text": "edited"},
			response:   `{"message":{"_id":"m1","rid":"r1","msg":"edited"},"success":true}`,
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/chat.update",
			wantQuery:  url.Values{},
			wantBody:   map[string]any{"roomId": "r1", "msgId": "m1", "text": "edited"},
		},
		{
			name:       "delete message",
			actionID:   "rocket_chat.delete_message",
			input:      map[string]any{"roomId": "r1", "msgId": "m1", "asUser": true},
			response:   `{"_id":"m1","success":true}`,
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/chat.delete",
			wantQuery:  url.Values{},
			wantBody:   map[string]any{"roomId": "r1", "msgId": "m1", "asUser": true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response = tt.response
			out, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
				ActionID:    tt.actionID,
				Input:       tt.input,
				Credentials: credentials,
			})
			if err != nil {
				t.Fatalf("Execute(%s) = %v", tt.actionID, err)
			}
			if captured.method != tt.wantMethod || captured.path != tt.wantPath {
				t.Fatalf("request = %s %s, want %s %s", captured.method, captured.path, tt.wantMethod, tt.wantPath)
			}
			if tt.wantQuery != nil && captured.query.Encode() != tt.wantQuery.Encode() {
				t.Fatalf("query = %q, want %q", captured.query.Encode(), tt.wantQuery.Encode())
			}
			if captured.header.Get("X-Auth-Token") != "token" || captured.header.Get("X-User-Id") != "u1" {
				t.Fatalf("auth headers = %q, %q", captured.header.Get("X-Auth-Token"), captured.header.Get("X-User-Id"))
			}
			if tt.wantBody != nil {
				var body map[string]any
				if err := json.Unmarshal([]byte(captured.body), &body); err != nil {
					t.Fatalf("body: %v", err)
				}
				if !reflect.DeepEqual(body, tt.wantBody) {
					t.Fatalf("body = %#v, want %#v", body, tt.wantBody)
				}
			} else if captured.body != "" {
				t.Fatalf("body = %q, want empty", captured.body)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("out = %#v", out)
			}
			if tt.actionID == "rocket_chat.get_me" {
				profile, _ := object["profile"].(map[string]any)
				if profile["_id"] != "u1" {
					t.Fatalf("profile = %#v", profile)
				}
			} else if object["success"] != true {
				t.Fatalf("out = %#v", out)
			}
		})
	}
}

func TestRocketChatInputValidation(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})
	executor := rocketChatTestExecutor(server)
	credentials := `{"baseUrl":"` + server.URL + `","userId":"u1","authToken":"token"}`

	tests := []struct {
		actionID string
		input    map[string]any
	}{
		{actionID: "rocket_chat.get_room", input: map[string]any{}},
		{actionID: "rocket_chat.list_channel_messages", input: map[string]any{}},
		{actionID: "rocket_chat.get_message", input: map[string]any{}},
		{actionID: "rocket_chat.post_message", input: map[string]any{}},
		{actionID: "rocket_chat.update_message", input: map[string]any{"roomId": "r1"}},
		{actionID: "rocket_chat.delete_message", input: map[string]any{"roomId": "r1"}},
		{actionID: "rocket_chat.unknown", input: map[string]any{}},
	}
	for _, tt := range tests {
		_, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
			ActionID:    tt.actionID,
			Input:       tt.input,
			Credentials: credentials,
		})
		if tt.actionID == "rocket_chat.unknown" {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
			continue
		}
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	for _, credential := range []string{
		``,
		`{"baseUrl":"` + server.URL + `"}`,
		`{"baseUrl":"` + server.URL + `","userId":"u1"}`,
		`{"userId":"u1","authToken":"token"}`,
	} {
		_, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
			ActionID:    "rocket_chat.get_me",
			Input:       map[string]any{},
			Credentials: credential,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestRocketChatIdentityAndErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"_id":"u1","username":"kim","name":"Kim"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := rocketChatTestExecutor(server)
	credentials := `{"baseUrl":"` + server.URL + `","userId":"fallback","authToken":"token"}`

	identity, err := executor.QueryIdentity(commsPrivateNetworkTestContext(), credentials)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if want := "rocket_chat:" + server.Listener.Addr().String() + ":u1"; identity != want {
		t.Fatalf("identity = %q, want %q", identity, want)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(commsPrivateNetworkTestContext(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusForbidden
	_, err = executor.QueryIdentity(commsPrivateNetworkTestContext(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusUnauthorized
	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID:    "rocket_chat.get_me",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID:    "rocket_chat.get_me",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusBadRequest
	response = `{"error":"invalid room"}`
	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID:    "rocket_chat.get_message",
		Input:       map[string]any{"msgId": "m1"},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status = http.StatusOK
	response = `not json`
	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID:    "rocket_chat.get_me",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
