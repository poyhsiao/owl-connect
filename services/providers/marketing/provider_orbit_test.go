package marketing

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const orbitCredentials = `{"apiKey":"orb-secret"}`

func newOrbitTestExecutor(t *testing.T, handler http.HandlerFunc) *orbitExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOrbitExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOrbitActions(t *testing.T) {
	t.Parallel()

	var idempotencyKey string
	executor := newOrbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/image.png" && r.Header.Get("Authorization") != "Bearer orb-secret" {
			t.Errorf("missing bearer auth")
		}
		idempotencyKey = r.Header.Get("Idempotency-Key")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/image.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
		case r.Method == http.MethodPost && r.URL.Path == "/v3/search":
			_, _ = io.WriteString(w, `{"search_id":"s1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/search/s1":
			_, _ = io.WriteString(w, `{"search_id":"s1","status":"completed"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/search/populations/quote":
			_, _ = io.WriteString(w, `{"price":5}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/search/populations":
			_, _ = io.WriteString(w, `{"job_id":"j1"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/enrich":
			_, _ = io.WriteString(w, `{"results":[{"request_id":"req-1"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/enrich/p1":
			if r.URL.Query().Get("format") != "json" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"profile_id":"p1"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/enrich/p1":
			_, _ = io.WriteString(w, `{"request_id":"req-1"}`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v3/enrich/requests/"):
			id := strings.TrimPrefix(r.URL.Path, "/v3/enrich/requests/")
			_, _ = fmt.Fprintf(w, `{"request_id":%q,"status":"completed"}`, id)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/watchers":
			_, _ = io.WriteString(w, `{"watcher_id":"w1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/watchers":
			_, _ = io.WriteString(w, `{"watchers":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/watchers/w1":
			_, _ = io.WriteString(w, `{"watcher_id":"w1"}`)
		case r.Method == http.MethodPatch && r.URL.Path == "/v3/watchers/w1":
			_, _ = io.WriteString(w, `{"watcher_id":"w1","enabled":false}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/v3/watchers/w1":
			_, _ = io.WriteString(w, `{"deleted":true}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/watchers/w1/runs":
			_, _ = io.WriteString(w, `{"runs":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/webhooks":
			_, _ = io.WriteString(w, `{"webhook_id":"wh1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/webhooks":
			_, _ = io.WriteString(w, `{"webhooks":[]}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/v3/webhooks/wh1":
			_, _ = io.WriteString(w, `{"deleted":true}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/webhooks/wh1/test":
			_, _ = io.WriteString(w, `{"success":true}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/faces/detect":
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				t.Errorf("expected multipart detect_faces body")
			}
			_, _ = io.WriteString(w, `{"faces":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/faces/index-search":
			_, _ = io.WriteString(w, `{"matches":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/search/bulk":
			_, _ = io.WriteString(w, `{"job_id":"j1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/search/bulk/j1":
			_, _ = io.WriteString(w, `{"job_id":"j1","status":"completed"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/search/bulk/j1/results":
			_, _ = io.WriteString(w, `{"results":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/search/bulk/j1/cancel":
			_, _ = io.WriteString(w, `{"cancelled":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"missing"}}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"orbit.search", map[string]any{"query": "Ada", "idempotencyKey": "idem-1"}},
		{"orbit.get_search", map[string]any{"search_id": "s1"}},
		{"orbit.quote_population", map[string]any{"population": map[string]any{"kind": "company", "id": "1"}}},
		{"orbit.search_population", map[string]any{"population": map[string]any{"kind": "company", "id": "1"}}},
		{"orbit.batch_enrich", map[string]any{"profile_ids": []any{"p1"}, "operation": "enrich"}},
		{"orbit.read_profile", map[string]any{"profile_id": "p1", "format": "json"}},
		{"orbit.enrich_profile", map[string]any{"profile_id": "p1", "operation": "enrich"}},
		{"orbit.get_enrichment", map[string]any{"request_id": "req-1"}},
		{"orbit.get_batch_enrichment", map[string]any{"request_ids": []any{"req-1", "req-2"}}},
		{"orbit.create_watcher", map[string]any{"orbit_id": "o1", "interval_seconds": 60}},
		{"orbit.list_watchers", map[string]any{}},
		{"orbit.get_watcher", map[string]any{"watcher_id": "w1"}},
		{"orbit.update_watcher", map[string]any{"watcher_id": "w1", "enabled": false}},
		{"orbit.delete_watcher", map[string]any{"watcher_id": "w1"}},
		{"orbit.list_watcher_runs", map[string]any{"watcher_id": "w1", "limit": 5}},
		{"orbit.create_webhook", map[string]any{"url": "https://example.com/hook"}},
		{"orbit.list_webhooks", map[string]any{}},
		{"orbit.delete_webhook", map[string]any{"webhook_id": "wh1"}},
		{"orbit.test_webhook", map[string]any{"webhook_id": "wh1", "event_type": "search.completed"}},
		{"orbit.detect_faces", map[string]any{"imageUrl": executor.baseURL + "/image.png"}},
		{"orbit.search_face_index", map[string]any{"image_url": "https://example.com/face.png"}},
		{"orbit.bulk_search", map[string]any{"request_id": "r1", "items": []any{}}},
		{"orbit.get_bulk_search", map[string]any{"job_id": "j1"}},
		{"orbit.get_bulk_results", map[string]any{"job_id": "j1", "offset": 0}},
		{"orbit.cancel_bulk_search", map[string]any{"job_id": "j1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: orbitCredentials,
			})
			if err != nil || out == nil {
				t.Fatalf("%s: %v, out=%v", tc.action, err, out)
			}
		})
	}
	if idempotencyKey != "" {
		t.Fatalf("idempotency key leaked from last request: %q", idempotencyKey)
	}
}

func TestOrbitValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOrbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_api_key","message":"orb-secret rejected"}}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"orbit.get_search", map[string]any{}},
		{"orbit.batch_enrich", map[string]any{"profile_ids": []any{"p1"}}},
		{"orbit.get_batch_enrichment", map[string]any{}},
		{"orbit.create_watcher", map[string]any{}},
		{"orbit.detect_faces", map[string]any{}},
		{"orbit.search_face_index", map[string]any{}},
	} {
		_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: orbitCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
			ActionID: "orbit.list_webhooks", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "orbit.list_webhooks", Credentials: orbitCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "orb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "orbit.unknown", Credentials: orbitCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOrbitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":"rate_limit","message":"slow down"}}`))
	})
	_, err = limited.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "orbit.list_webhooks", Credentials: orbitCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
