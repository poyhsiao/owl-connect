package comms

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pushoverTestCredentials = `{"apiKey":"pushover-secret","teamToken":"pushover-team-secret"}`

func newPushoverTestExecutor(t *testing.T, handler http.HandlerFunc) *pushoverExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPushoverExecutor()
	executor.client, executor.baseURL, executor.iconBaseURL = server.Client(), server.URL+"/1", server.URL+"/icons"
	return executor
}

func TestPushoverActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"pushover.send_message", map[string]any{"user": "u1", "message": "hello"}, http.MethodPost, "/1/messages.json", ""},
		{"pushover.validate_user_or_group", map[string]any{"user": "u1"}, http.MethodPost, "/1/users/validate.json", ""},
		{"pushover.get_app_limits", map[string]any{}, http.MethodGet, "/1/apps/limits.json", "token=pushover-secret"},
		{"pushover.get_receipt_status", map[string]any{"receipt": "r1"}, http.MethodGet, "/1/receipts/r1.json", "token=pushover-secret"},
		{"pushover.cancel_receipt_retries", map[string]any{"receipt": "r1"}, http.MethodPost, "/1/receipts/r1/cancel.json", ""},
		{"pushover.cancel_retries_by_tag", map[string]any{"tag": "t1"}, http.MethodPost, "/1/receipts/cancel_by_tag/t1.json", ""},
		{"pushover.update_glances", map[string]any{"user": "u1", "title": "t"}, http.MethodPost, "/1/glances.json", ""},
		{"pushover.create_group", map[string]any{"name": "ops"}, http.MethodPost, "/1/groups.json", ""},
		{"pushover.list_groups", map[string]any{}, http.MethodGet, "/1/groups.json", "token=pushover-secret"},
		{"pushover.get_group", map[string]any{"group_key": "g1"}, http.MethodGet, "/1/groups/g1.json", "token=pushover-secret"},
		{"pushover.add_group_user", map[string]any{"group_key": "g1", "user": "u1"}, http.MethodPost, "/1/groups/g1/add_user.json", ""},
		{"pushover.remove_group_user", map[string]any{"group_key": "g1", "user": "u1"}, http.MethodPost, "/1/groups/g1/remove_user.json", ""},
		{"pushover.disable_group_user", map[string]any{"group_key": "g1", "user": "u1"}, http.MethodPost, "/1/groups/g1/disable_user.json", ""},
		{"pushover.enable_group_user", map[string]any{"group_key": "g1", "user": "u1"}, http.MethodPost, "/1/groups/g1/enable_user.json", ""},
		{"pushover.rename_group", map[string]any{"group_key": "g1", "name": "new"}, http.MethodPost, "/1/groups/g1/rename.json", ""},
		{"pushover.assign_license", map[string]any{"user": "u1"}, http.MethodPost, "/1/licenses/assign.json", ""},
		{"pushover.check_license_credits", map[string]any{}, http.MethodGet, "/1/licenses.json", "token=pushover-secret"},
		{"pushover.add_team_user", map[string]any{"email": "a@example.com"}, http.MethodPost, "/1/teams/add_user.json", ""},
		{"pushover.remove_team_user", map[string]any{"email": "a@example.com"}, http.MethodPost, "/1/teams/remove_user.json", ""},
		{"pushover.client_login", map[string]any{"email": "a@example.com", "password": "pw"}, http.MethodPost, "/1/users/login.json", ""},
		{"pushover.register_client_device", map[string]any{"secret": "s1", "name": "phone"}, http.MethodPost, "/1/devices.json", ""},
		{"pushover.fetch_client_messages", map[string]any{"secret": "s1", "device_id": "d1"}, http.MethodGet, "/1/messages.json", "device_id=d1&secret=s1"},
		{"pushover.ack_delete_messages_up_to_id", map[string]any{"secret": "s1", "device_id": "d1", "message": "42"}, http.MethodPost, "/1/devices/d1/update_highest_message.json", ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPushoverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":1,"request":"req1","limit":10000,"remaining":9000,"reset":1,"credits":5,"id":"u1","secret":"client-secret","group":"g1","name":"ops","users":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: pushoverTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}

	// Local-only actions and icon downloads.
	executor := newPushoverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/icons/bell.png" {
			_, _ = w.Write([]byte("png-bytes"))
			return
		}
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	icon, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushover.get_app_icon_image", Input: map[string]any{"icon": "bell"}, Credentials: pushoverTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_app_icon_image: %v", err)
	}
	if result, ok := icon.(map[string]any); !ok || result["dataBase64"] != base64.StdEncoding.EncodeToString([]byte("png-bytes")) {
		t.Fatalf("icon = %v", icon)
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"pushover.get_app_token", map[string]any{}},
		{"pushover.get_team_api_token", map[string]any{}},
		{"pushover.subscription_flow", map[string]any{"subscription_code": "sub1"}},
	} {
		if out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: pushoverTestCredentials,
		}); err != nil || out == nil {
			t.Fatalf("%s: out=%v err=%v", tc.action, out, err)
		}
	}
}

func TestPushoverValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPushoverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":0,"errors":["pushover-secret rejected"]}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"pushover.send_message", map[string]any{"user": "u1"}},
		{"pushover.assign_license", map[string]any{}},
		{"pushover.get_receipt_status", map[string]any{}},
		{"pushover.add_group_user", map[string]any{"group_key": "g1"}},
		{"pushover.store_team_api_token", map[string]any{"token": "new-team-token"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: pushoverTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushover.get_app_limits", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushover.get_app_limits", Credentials: pushoverTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pushover-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushover.unknown", Credentials: pushoverTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newPushoverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"status":0,"errors":["slow down"]}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushover.get_app_limits", Credentials: pushoverTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}

func TestPushoverSendMessageCredentialsAndAttachment(t *testing.T) {
	t.Parallel()

	var gotForm string
	executor := newPushoverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 8192)
		n, _ := r.Body.Read(buf)
		gotForm = string(buf[:n])
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"request":"req1"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "pushover.send_message",
		Input:       map[string]any{"token": "override-token", "user": "u1", "message": "hello", "html": true},
		Credentials: pushoverTestCredentials,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(gotForm, "token=override-token") || !strings.Contains(gotForm, "html=1") {
		t.Fatalf("form = %q", gotForm)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "pushover.send_message",
		Input:       map[string]any{"user": "u1", "message": "hello", "attachment_base64": base64.StdEncoding.EncodeToString([]byte("image")), "attachment_type": "image/png"},
		Credentials: pushoverTestCredentials,
	})
	if err != nil {
		t.Fatalf("Execute with attachment: %v", err)
	}
}
