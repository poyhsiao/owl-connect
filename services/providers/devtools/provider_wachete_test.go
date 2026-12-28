package devtools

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

func newWacheteTestExecutor(t *testing.T, handler http.HandlerFunc) *wacheteExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWacheteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func wacheteExecute(executor *wacheteExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

type wacheteRecorded struct {
	path, method, auth, query, body string
}

func TestWacheteActions(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var requests []wacheteRecorded
	executor := newWacheteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, wacheteRecorded{
			r.URL.Path, r.Method, r.Header.Get("Authorization"), r.URL.RawQuery, string(body),
		})
		mu.Unlock()
		if r.URL.Path == "/thirdparty/v1/user/apilogin" {
			_, _ = w.Write([]byte(`{"token":"session-secret"}`))
			return
		}
		switch {
		case r.URL.Path == "/thirdparty/v1/task" && r.Method == http.MethodPut:
			_, _ = w.Write([]byte(`{"id":"t1","name":"Site"}`))
		case r.URL.Path == "/thirdparty/v1/task/t1" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"t1"}`))
		case r.URL.Path == "/thirdparty/v1/folder/list":
			_, _ = w.Write([]byte(`{"subfolders":[],"tasks":[{"id":"t1"}],"path":[],"continuationToken":"next"}`))
		case r.URL.Path == "/thirdparty/v1/data/list/t1":
			_, _ = w.Write([]byte(`{"data":[{"id":"d1"}]}`))
		case r.URL.Path == "/thirdparty/v1/notification/list":
			_, _ = w.Write([]byte(`{"data":[{"id":"n1"}]}`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	get := func() []wacheteRecorded {
		mu.Lock()
		defer mu.Unlock()
		return append([]wacheteRecorded(nil), requests...)
	}
	const creds = `{"apiKey":"wachete-secret","userId":"u1"}`

	out, err := wacheteExecute(executor, "wachete.create_or_update_monitor", map[string]any{
		"name": "Site", "url": "https://example.com",
	}, creds)
	if err != nil {
		t.Fatalf("create_or_update_monitor: %v", err)
	}
	reqs := get()
	if len(reqs) != 2 || reqs[0].path != "/thirdparty/v1/user/apilogin" || !strings.Contains(reqs[0].body, `"apiKey":"wachete-secret"`) {
		t.Fatalf("requests = %#v", reqs)
	}
	if reqs[1].auth != "Bearer session-secret" || reqs[1].method != http.MethodPut || !strings.Contains(reqs[1].body, `"name":"Site"`) {
		t.Fatalf("request = %#v", reqs[1])
	}
	if out.(map[string]any)["monitor"].(map[string]any)["id"] != "t1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = wacheteExecute(executor, "wachete.list_folder_content", nil, creds)
	if err != nil {
		t.Fatalf("list_folder_content: %v", err)
	}
	if out.(map[string]any)["continuationToken"] != "next" {
		t.Fatalf("out = %#v", out)
	}

	out, err = wacheteExecute(executor, "wachete.delete_monitor", map[string]any{"id": "t1"}, creds)
	if err != nil {
		t.Fatalf("delete_monitor: %v", err)
	}
	if out.(map[string]any)["deleted"] != true || out.(map[string]any)["id"] != "t1" {
		t.Fatalf("out = %#v", out)
	}

	for _, tc := range []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{"wachete.get_monitor", map[string]any{"id": "t1"}, "/thirdparty/v1/task/t1"},
		{"wachete.get_monitor_history", map[string]any{"id": "t1"}, "/thirdparty/v1/data/list/t1"},
		{"wachete.list_notifications", nil, "/thirdparty/v1/notification/list"},
	} {
		if _, err := wacheteExecute(executor, tc.action, tc.input, creds); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		reqs = get()
		if reqs[len(reqs)-1].path != tc.wantPath {
			t.Fatalf("%s path = %s, want %s", tc.action, reqs[len(reqs)-1].path, tc.wantPath)
		}
	}
}

func TestWacheteValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWacheteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/user/apilogin") {
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"token":"test-token"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad wachete-secret"}`))
	})
	const creds = `{"apiKey":"wachete-secret","userId":"u1"}`
	_, err := wacheteExecute(executor, "wachete.create_or_update_monitor", nil, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = wacheteExecute(executor, "wachete.get_monitor", nil, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = wacheteExecute(executor, "wachete.get_monitor", map[string]any{"id": "t1"}, `{"apiKey":"wachete-secret"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = wacheteExecute(executor, "wachete.get_monitor", map[string]any{"id": "t1"}, creds)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wachete-secret") {
		t.Fatalf("credential leaked in %v", err)
	}
}
