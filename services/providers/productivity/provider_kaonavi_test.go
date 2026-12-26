package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func kaonaviTestServer(t *testing.T, failToken bool) (*kaonaviExecutor, *[]string) {
	t.Helper()
	var seen []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.URL.Path == "/token" {
			if failToken || r.Header.Get("Authorization") != "Basic Y2tleTpzZWNyZXQ=" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"errors":["invalid credentials"]}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"kaonavi-token","expire_in":3600}`))
			return
		}
		if r.Header.Get("Kaonavi-Token") != "kaonavi-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/users/7" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"path":"` + r.URL.Path + `"}`))
	})
	executor := NewKaonaviExecutor()
	executor.baseURL = server.URL
	executor.client = server.Client()

	return executor, &seen
}

func TestKaonaviCustomCredentialActions(t *testing.T) {
	t.Parallel()
	executor, seen := kaonaviTestServer(t, false)
	credentials := `{"consumerKey":"ckey","consumerSecret":"secret"}`
	ctx := context.Background()

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"kaonavi.list_members", map[string]any{"updatedSince": "2026-01-01"}},
		{"kaonavi.create_members", map[string]any{"members": []any{map[string]any{"code": "E1"}}, "dryRun": true}},
		{"kaonavi.get_member_layout", nil},
		{"kaonavi.list_sheet_layouts", nil},
		{"kaonavi.get_sheet_layout", map[string]any{"sheetId": 3}},
		{"kaonavi.get_sheet", map[string]any{"sheetId": 3, "getCalcType": 1}},
		{"kaonavi.update_sheet", map[string]any{"sheetId": 3, "members": []any{map[string]any{"code": "E1"}}}},
		{"kaonavi.append_sheet_records", map[string]any{"sheetId": 3, "members": []any{map[string]any{"code": "E1"}}}},
		{"kaonavi.list_departments", nil},
		{"kaonavi.list_users", nil},
		{"kaonavi.get_user", map[string]any{"userId": 7}},
		{"kaonavi.create_user", map[string]any{"user": map[string]any{"email": "a@b.test"}}},
		{"kaonavi.update_user", map[string]any{"userId": 7, "user": map[string]any{"is_active": false}}},
		{"kaonavi.delete_user", map[string]any{"userId": 7}},
		{"kaonavi.create_users", map[string]any{"users": []any{map[string]any{"email": "a@b.test"}}}},
		{"kaonavi.update_users", map[string]any{"users": []any{map[string]any{"id": 7}}}},
		{"kaonavi.list_roles", nil},
		{"kaonavi.list_enum_options", nil},
		{"kaonavi.get_enum_options", map[string]any{"customFieldId": 5}},
		{"kaonavi.get_task", map[string]any{"taskId": 11}},
		{"kaonavi.list_member_photo_urls", nil},
		{"kaonavi.list_sheet_file_urls", map[string]any{"sheetId": 3, "customFieldId": 5}},
		{"kaonavi.update_members", map[string]any{"members": []any{map[string]any{"code": "E1"}}}},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Input: tc.input, Credentials: credentials})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if tc.action == "kaonavi.delete_user" && out.(map[string]any)["success"] != true {
			t.Fatalf("delete_user = %#v", out)
		}
	}
	if (*seen)[0] != "POST /token" || !strings.Contains(strings.Join(*seen, ","), "GET /members?updated_since=2026-01-01") {
		t.Fatalf("seen = %v", *seen)
	}
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kaonavi.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kaonavi.get_user", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	for _, bad := range []string{"", "not-json", `{"consumerKey":"ckey"}`, `{"consumerKey":"a:b","consumerSecret":"secret"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "kaonavi.list_roles", Credentials: bad})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestKaonaviTokenErrorRedaction(t *testing.T) {
	t.Parallel()
	executor, _ := kaonaviTestServer(t, true)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "kaonavi.list_roles",
		Credentials: `{"consumerKey":"ckey","consumerSecret":"secret"}`,
	})
	if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "Y2tleTpzZWNyZXQ=") {
		t.Fatalf("token error/redaction failed: %v", err)
	}
}
