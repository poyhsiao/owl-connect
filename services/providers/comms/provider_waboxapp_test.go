package comms

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newWaboxappTestExecutor(t *testing.T, handler http.HandlerFunc) *waboxappExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWaboxappExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func waboxappExecute(executor *waboxappExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

func TestWaboxappActions(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var gotPath, gotMethod, gotQuery, gotForm string
	executor := newWaboxappTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		gotPath, gotMethod, gotQuery, gotForm = r.URL.Path, r.Method, r.URL.RawQuery, r.PostForm.Encode()
		mu.Unlock()
		if r.URL.Path == "/api/status/u1" {
			_, _ = w.Write([]byte(`{"success":true,"uid":"u1","alias":"Phone","battery":"87","plugged":"1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"custom_uid":"cid-1"}`))
	})
	get := func() (string, string, string, string) {
		mu.Lock()
		defer mu.Unlock()
		return gotPath, gotMethod, gotQuery, gotForm
	}
	const creds = `{"apiKey":"wa-secret","uid":"u1"}`

	out, err := waboxappExecute(executor, "waboxapp.get_account_status", nil, creds)
	if err != nil {
		t.Fatalf("get_account_status: %v", err)
	}
	path, method, query, _ := get()
	if path != "/api/status/u1" || method != http.MethodGet || !strings.Contains(query, "token=wa-secret") {
		t.Fatalf("request = %s %s %s", method, path, query)
	}
	account := out.(map[string]any)["account"].(map[string]any)
	if account["alias"] != "Phone" || account["plugged"] != true {
		t.Fatalf("out = %#v", out)
	}

	out, err = waboxappExecute(executor, "waboxapp.send_chat", map[string]any{
		"to": "15551234567", "customUid": "cid-1", "text": "hello",
	}, creds)
	if err != nil {
		t.Fatalf("send_chat: %v", err)
	}
	path, method, _, form := get()
	if path != "/api/send/chat" || method != http.MethodPost || !strings.Contains(form, "text=hello") || !strings.Contains(form, "token=wa-secret") || !strings.Contains(form, "uid=u1") {
		t.Fatalf("request = %s %s %s", method, path, form)
	}
	if out.(map[string]any)["customUid"] != "cid-1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = waboxappExecute(executor, "waboxapp.send_image", map[string]any{
		"to": "15551234567", "customUid": "cid-2", "imageUrl": "https://example.com/a.png", "caption": "pic",
	}, creds)
	if err != nil {
		t.Fatalf("send_image: %v", err)
	}
	path, _, _, form = get()
	if path != "/api/send/image" || !strings.Contains(form, "url=https") || !strings.Contains(form, "caption=pic") {
		t.Fatalf("request = %s %s", path, form)
	}

	for _, tc := range []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{action: "waboxapp.send_link", input: map[string]any{"to": "1", "customUid": "c", "linkUrl": "https://example.com"}, wantPath: "/api/send/link"},
		{action: "waboxapp.send_media", input: map[string]any{"to": "1", "customUid": "c", "mediaUrl": "https://example.com/v.mp4"}, wantPath: "/api/send/media"},
	} {
		if _, err := waboxappExecute(executor, tc.action, tc.input, creds); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		path, _, _, _ = get()
		if path != tc.wantPath {
			t.Fatalf("%s path = %s, want %s", tc.action, path, tc.wantPath)
		}
	}
}

func TestWaboxappValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWaboxappTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"success":false,"error":"invalid wa-secret"}`))
	})
	const creds = `{"apiKey":"wa-secret","uid":"u1"}`
	_, err := waboxappExecute(executor, "waboxapp.send_chat", map[string]any{"to": "1"}, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = waboxappExecute(executor, "waboxapp.get_account_status", nil, `{"apiKey":"wa-secret"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = waboxappExecute(executor, "waboxapp.get_account_status", nil, creds)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wa-secret") {
		t.Fatalf("credential leaked in %v", err)
	}
}
