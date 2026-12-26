package devtools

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

const muxTestCredentials = `{"apiKey":"mux-secret","tokenId":"mux-id"}`

func newMuxTestExecutor(t *testing.T, handler http.HandlerFunc) *muxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMuxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMuxActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotAuth string
	var gotBody map[string]any
	executor := newMuxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		if r.URL.Path == "/video/v1/assets" && r.Method == http.MethodGet || r.URL.Path == "/video/v1/uploads" && r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"data":[{"id":"a1"}],"next_cursor":"c2"}`)
		} else {
			_, _ = io.WriteString(w, `{"data":{"id":"a1"},"next_cursor":"c2"}`)
		}
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"mux.create_asset", http.MethodPost, "/video/v1/assets", map[string]any{"sourceUrl": "https://example.com/v.mp4"}},
		{"mux.list_assets", http.MethodGet, "/video/v1/assets", map[string]any{"limit": float64(10)}},
		{"mux.get_asset", http.MethodGet, "/video/v1/assets/a1", map[string]any{"assetId": "a1"}},
		{"mux.update_asset", http.MethodPatch, "/video/v1/assets/a1", map[string]any{"assetId": "a1", "passthrough": "p"}},
		{"mux.delete_asset", http.MethodDelete, "/video/v1/assets/a1", map[string]any{"assetId": "a1"}},
		{"mux.create_playback_id", http.MethodPost, "/video/v1/assets/a1/playback-ids", map[string]any{"assetId": "a1", "policy": "public"}},
		{"mux.create_direct_upload", http.MethodPost, "/video/v1/uploads", map[string]any{"corsOrigin": "https://example.com"}},
		{"mux.get_direct_upload", http.MethodGet, "/video/v1/uploads/u1", map[string]any{"uploadId": "u1"}},
		{"mux.list_direct_uploads", http.MethodGet, "/video/v1/uploads", map[string]any{}},
		{"mux.cancel_direct_upload", http.MethodPut, "/video/v1/uploads/u1/cancel", map[string]any{"uploadId": "u1"}},
		{"mux.get_playback_id", http.MethodGet, "/video/v1/playback-ids/pb1", map[string]any{"playbackId": "pb1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: muxTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || !strings.HasPrefix(gotAuth, "Basic ") || out == nil {
				t.Errorf("got %s %s auth=%q out=%#v", gotMethod, gotPath, gotAuth, out)
			}
			if tc.action == "mux.create_asset" && gotBody["inputs"] == nil {
				t.Errorf("body=%#v", gotBody)
			}
		})
	}
}

func TestMuxErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMuxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"messages":["mux-secret rejected"]}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mux.create_asset", Input: map[string]any{"sourceUrl": "http://127.0.0.1/x.mp4"}, Credentials: muxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mux.update_asset", Input: map[string]any{"assetId": "a1"}, Credentials: muxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mux.list_assets", Credentials: `{"apiKey":"mux-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mux.unknown", Credentials: muxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mux.list_assets", Credentials: muxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mux-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
