package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

type viggleRecordedRequest struct {
	path, auth, method, contentType, body string
}

type viggleRecorder struct {
	mu   sync.Mutex
	last viggleRecordedRequest
}

func (r *viggleRecorder) capture(req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.last = viggleRecordedRequest{
		path: req.URL.Path, auth: req.Header.Get("Authorization"),
		method: req.Method, contentType: req.Header.Get("Content-Type"), body: string(body),
	}
	r.mu.Unlock()
}

func (r *viggleRecorder) get() viggleRecordedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

func newViggleTestExecutor(t *testing.T, handler http.HandlerFunc) *viggleExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewViggleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func viggleExecute(executor *viggleExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

func TestViggleActions(t *testing.T) {
	t.Parallel()
	var recorder viggleRecorder
	executor := newViggleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		recorder.capture(r)
		if r.URL.Path == "/api/characters" {
			_, _ = w.Write([]byte(`{"characters":[{"id":"c1"}],"total":1}`))
			return
		}
		if r.URL.Path == "/api/scenes" {
			_, _ = w.Write([]byte(`{"scenes":[{"id":"s1"}],"total":1}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"obj-1","balance":42}`))
	})

	const creds = `{"apiKey":"viggle-secret"}`
	out, err := viggleExecute(executor, "viggle.get_credit_balance", nil, creds)
	if err != nil {
		t.Fatalf("get_credit_balance: %v", err)
	}
	got := recorder.get()
	if got.path != "/api/credits" || got.auth != "Bearer viggle-secret" {
		t.Fatalf("request = %s %s", got.path, got.auth)
	}
	if out.(map[string]any)["credit_balance"].(map[string]any)["balance"] != float64(42) {
		t.Fatalf("out = %#v", out)
	}

	out, err = viggleExecute(executor, "viggle.create_character", map[string]any{
		"name": "Ada", "image_url": "https://example.com/ada.png",
	}, creds)
	if err != nil {
		t.Fatalf("create_character: %v", err)
	}
	got = recorder.get()
	if got.path != "/api/characters/preprocess" || !strings.Contains(got.body, `name="name"`) || !strings.Contains(got.body, "\r\n\r\nAda\r\n") || !strings.Contains(got.contentType, "multipart/form-data") {
		t.Fatalf("request = %s content-type=%q %s", got.path, got.contentType, got.body)
	}
	if out.(map[string]any)["character"] == nil {
		t.Fatalf("out = %#v", out)
	}

	out, err = viggleExecute(executor, "viggle.list_characters", map[string]any{"limit": float64(3)}, creds)
	if err != nil {
		t.Fatalf("list_characters: %v", err)
	}
	if out.(map[string]any)["total"] != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = viggleExecute(executor, "viggle.create_render_job", map[string]any{
		"character_id": "c1", "scene_id": "s1",
	}, creds)
	if err != nil {
		t.Fatalf("create_render_job: %v", err)
	}
	got = recorder.get()
	if got.path != "/api/render" || !strings.Contains(got.body, `name="character_id"`) {
		t.Fatalf("request = %s %s", got.path, got.body)
	}

	out, err = viggleExecute(executor, "viggle.get_render_job_status", map[string]any{"job_id": "j1"}, creds)
	if err != nil {
		t.Fatalf("get_render_job_status: %v", err)
	}
	got = recorder.get()
	if got.path != "/api/render/j1" || got.auth != "" || got.method != http.MethodGet {
		t.Fatalf("request = %s %s %s", got.method, got.path, got.auth)
	}
	if out.(map[string]any)["render"] == nil {
		t.Fatalf("out = %#v", out)
	}

	for _, tc := range []struct {
		action               string
		input                map[string]any
		wantPath, wantMethod string
	}{
		{"viggle.get_character", map[string]any{"character_id": "c1"}, "/api/characters/c1", "GET"},
		{"viggle.delete_character", map[string]any{"character_id": "c1"}, "/api/characters/c1", "DELETE"},
		{"viggle.import_template", map[string]any{"template_uuid": "t1"}, "/api/scenes/import", "POST"},
		{"viggle.list_scenes", nil, "/api/scenes", "GET"},
		{"viggle.get_scene", map[string]any{"scene_id": "s1"}, "/api/scenes/s1", "GET"},
		{"viggle.delete_scene", map[string]any{"scene_id": "s1"}, "/api/scenes/s1", "DELETE"},
	} {
		if _, err := viggleExecute(executor, tc.action, tc.input, creds); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		got = recorder.get()
		if got.path != tc.wantPath || got.method != tc.wantMethod {
			t.Fatalf("%s = %s %s, want %s %s", tc.action, got.method, got.path, tc.wantMethod, tc.wantPath)
		}
	}
}

func TestViggleValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newViggleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":{"message":"invalid viggle-secret"}}`))
	})

	const creds = `{"apiKey":"viggle-secret"}`
	_, err := viggleExecute(executor, "viggle.create_render_job", nil, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = viggleExecute(executor, "viggle.create_render_job", map[string]any{"bg_color": "#fff"}, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = viggleExecute(executor, "viggle.create_character", map[string]any{"name": "Ada"}, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = viggleExecute(executor, "viggle.get_scene", nil, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = viggleExecute(executor, "viggle.get_credit_balance", nil, `{}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = viggleExecute(executor, "viggle.get_credit_balance", nil, creds)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "viggle-secret") {
		t.Fatalf("credential leaked in %v", err)
	}
}
