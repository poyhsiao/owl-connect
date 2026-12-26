package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bannerbearTestCredentials = `{"apiKey":"secret"}`

func newBannerbearTestExecutor(t *testing.T, handler http.HandlerFunc) *bannerbearExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBannerbearExecutor()
	executor.client, executor.baseURL, executor.syncURL = server.Client(), server.URL, server.URL

	return executor
}

func TestBannerbearReadActions(t *testing.T) {
	t.Parallel()

	executor := newBannerbearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/v2/auth":
			if got := r.URL.Query().Get("project_id"); got != "proj-1" {
				t.Errorf("project_id = %q", got)
			}
			_, _ = io.WriteString(w, `{"project":"Acme"}`)
		case "/v2/templates":
			query := r.URL.Query()
			if query.Get("page") != "2" || query.Get("limit") != "25" || query.Get("extended") != "true" || query.Get("tag") != "promo" {
				t.Errorf("templates query = %#v", query)
			}
			_, _ = io.WriteString(w, `{"templates":[{"uid":"t1"}]}`)
		case "/v2/templates/t1":
			if got := r.URL.Query().Get("extended"); got != "true" {
				t.Errorf("extended = %q", got)
			}
			_, _ = io.WriteString(w, `{"uid":"t1","name":"Promo"}`)
		case "/v2/images/img-1":
			_, _ = io.WriteString(w, `{"uid":"img-1","status":"completed"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	auth, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bannerbear.get_auth", Credentials: bannerbearTestCredentials,
		Input: map[string]any{"project_id": "proj-1"},
	})
	if err != nil || auth.(map[string]any)["project"] != "Acme" {
		t.Fatalf("get_auth = %#v, %v", auth, err)
	}

	templates, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bannerbear.list_templates", Credentials: bannerbearTestCredentials,
		Input: map[string]any{"page": float64(2), "limit": float64(25), "extended": true, "tag": "promo"},
	})
	if err != nil {
		t.Fatalf("list_templates: %v", err)
	}
	if items := templates.(map[string]any)["templates"].([]any); len(items) != 1 {
		t.Fatalf("templates = %#v", templates)
	}

	template, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bannerbear.get_template", Credentials: bannerbearTestCredentials,
		Input: map[string]any{"uid": "t1", "extended": true},
	})
	if err != nil || template.(map[string]any)["template"].(map[string]any)["name"] != "Promo" {
		t.Fatalf("get_template = %#v, %v", template, err)
	}

	image, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bannerbear.get_image", Credentials: bannerbearTestCredentials,
		Input: map[string]any{"uid": "img-1"},
	})
	if err != nil || image.(map[string]any)["image"].(map[string]any)["status"] != "completed" {
		t.Fatalf("get_image = %#v, %v", image, err)
	}
}

func TestBannerbearCreateImageSync(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newBannerbearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/images" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = io.WriteString(w, `{"uid":"img-2","status":"completed"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bannerbear.create_image_sync", Credentials: bannerbearTestCredentials,
		Input: map[string]any{
			"template":      "t1",
			"modifications": []any{map[string]any{"name": "headline", "text": "Hello"}},
			"transparent":   true,
			"metadata":      "job-1",
		},
	})
	if err != nil {
		t.Fatalf("create_image_sync: %v", err)
	}
	if gotBody["template"] != "t1" || gotBody["transparent"] != true || gotBody["metadata"] != "job-1" {
		t.Fatalf("body = %#v", gotBody)
	}
	if _, ok := gotBody["render_pdf"]; ok {
		t.Fatalf("unset render_pdf sent: %#v", gotBody)
	}
	if out.(map[string]any)["image"].(map[string]any)["uid"] != "img-2" {
		t.Fatalf("output = %#v", out)
	}
}

func TestBannerbearInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBannerbearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, tc := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"template missing uid", "bannerbear.get_template", nil},
		{"image missing uid", "bannerbear.get_image", nil},
		{"create missing template", "bannerbear.create_image_sync", map[string]any{"modifications": []any{map[string]any{"name": "x"}}}},
		{"create missing modifications", "bannerbear.create_image_sync", map[string]any{"template": "t1"}},
		{"create empty modifications", "bannerbear.create_image_sync", map[string]any{"template": "t1", "modifications": []any{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: bannerbearTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBannerbearUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status int
		body   string
		code   string
		want   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusNotFound, `{"message":"missing"}`, "invalid_input", http.StatusUnprocessableEntity},
		{http.StatusPaymentRequired, `{"message":"upgrade"}`, "provider_error", http.StatusPaymentRequired},
		{http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			executor := newBannerbearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "bannerbear.get_auth", Credentials: bannerbearTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestBannerbearCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBannerbearTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "bannerbear.get_auth", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBannerbearUsesCredentialProjectID(t *testing.T) {
	t.Parallel()

	var gotQuery string
	var gotBody map[string]any
	executor := NewBannerbearExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		} else {
			gotQuery = r.URL.Query().Get("project_id")
		}
		_, _ = io.WriteString(w, `{"message":"ok","id":"img-1"}`)
	})
	executor.client, executor.baseURL, executor.syncURL = server.Client(), server.URL, server.URL
	credentials := `{"apiKey":"secret","projectId":"proj-cred"}`

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bannerbear.get_auth", Credentials: credentials,
	}); err != nil {
		t.Fatalf("get_auth: %v", err)
	}
	if gotQuery != "proj-cred" {
		t.Fatalf("project_id = %q, want proj-cred", gotQuery)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bannerbear.create_image_sync",
		Credentials: credentials,
		Input:       map[string]any{"template": "tpl-1", "modifications": []any{map[string]any{"name": "title", "text": "hi"}}},
	})
	if err != nil {
		t.Fatalf("create_image_sync: %v", err)
	}
	if gotBody["project_id"] != "proj-cred" {
		t.Fatalf("body project_id = %v, want proj-cred", gotBody["project_id"])
	}
}

func TestBannerbearProxyUsesSyncHostForSyncImages(t *testing.T) {
	t.Parallel()

	var syncBody map[string]any
	syncServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&syncBody)
		_, _ = io.WriteString(w, `{"id":"img-1"}`)
	})
	apiServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("sync image request hit api host: %s", r.URL.Path)
	})
	proxy := NewBannerbearProxy()
	proxy.baseURL = strings.Replace(apiServer.URL, "127.0.0.1", "localhost", 1)
	proxy.syncURL = strings.Replace(syncServer.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	_, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method:      http.MethodPost,
		Path:        "/v2/images",
		Body:        []byte(`{"template":"tpl-1"}`),
		Credentials: `{"apiKey":"secret","projectId":"proj-cred"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if syncBody["template"] != "tpl-1" || syncBody["project_id"] != "proj-cred" {
		t.Fatalf("sync body = %#v", syncBody)
	}
}

func TestBannerbearProxySyncBodyEdgeCases(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		body       string
		wantStatus int
	}{
		{name: "null body", body: `null`},
		{name: "non-object body", body: `[]`, wantStatus: http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var gotBody map[string]any
			server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"id":"img-1"}`)
			})
			proxy := NewBannerbearProxy()
			proxy.syncURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
			proxy.forward.Resolve = providertest.PublicResolve

			_, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
				Method:      http.MethodPost,
				Path:        "/v2/images",
				Body:        []byte(tc.body),
				Credentials: `{"apiKey":"secret","projectId":"proj-cred"}`,
			})
			if tc.wantStatus != 0 {
				providertest.RequireRuntimeStatus(t, err, "invalid_input", tc.wantStatus)
				return
			}
			if err != nil {
				t.Fatalf("proxy: %v", err)
			}
			if gotBody["project_id"] != "proj-cred" {
				t.Fatalf("body = %#v, want project_id proj-cred", gotBody)
			}
		})
	}
}

func TestBannerbearUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBannerbearExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bannerbear.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
