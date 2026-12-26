package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const demodeskTestCredentials = `{"apiKey":"demodesk-secret"}`

func newDemodeskTestExecutor(t *testing.T, handler http.HandlerFunc) *demodeskExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDemodeskExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDemodeskActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            map[string]string
		wantBody             bool
		response             string
		wantField            string
	}{
		{"demodesk.get_current_user", http.MethodGet, "/me", nil, nil, false, `{"data":{"email":"ada@example.com"}}`, "user"},
		{"demodesk.list_users", http.MethodGet, "/users", map[string]any{"search": "ada", "limit": float64(5)}, map[string]string{"search": "ada", "limit": "5"}, false, `{"data":[{"id":1}],"meta":{"nextCursor":"c2"}}`, "users"},
		{"demodesk.list_recordings", http.MethodGet, "/recordings", map[string]any{"filters": map[string]any{"status": []any{"done"}}}, map[string]string{"filter[status][]": "done"}, false, `{"data":[{"token":"t1"}],"meta":{}}`, "recordings"},
		{"demodesk.get_recording", http.MethodGet, "/recordings/t1", map[string]any{"token": "t1"}, nil, false, `{"data":{"token":"t1"}}`, "recording"},
		{"demodesk.get_recording_transcript", http.MethodGet, "/recordings/t1/transcript", map[string]any{"token": "t1", "lang": "en", "format": "json"}, map[string]string{"lang": "en", "format": "json"}, false, `{"data":{"segments":[]}}`, "transcript"},
		{"demodesk.batch_get_recording_transcripts", http.MethodPost, "/transcripts/batch", map[string]any{"recordingTokens": []any{"t1", "t2"}, "lang": "en"}, nil, true, `{"data":[],"meta":{}}`, "results"},
		{"demodesk.list_recording_summaries", http.MethodGet, "/recordings/t1/summaries", map[string]any{"token": "t1"}, nil, false, `{"data":[]}`, "summaries"},
		{"demodesk.list_recording_scorecards", http.MethodGet, "/recordings/t1/scorecards", map[string]any{"token": "t1"}, nil, false, `{"data":[]}`, "scorecards"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newDemodeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: demodeskTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer demodesk-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			if tc.wantBody && len(gotBody) == 0 {
				t.Error("expected JSON body")
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestDemodeskTranscriptStatusAndErrors(t *testing.T) {
	t.Parallel()

	statusServer := newDemodeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	out, err := statusServer.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "demodesk.get_recording_transcript", Input: map[string]any{"token": "t1"},
		Credentials: demodeskTestCredentials,
	})
	if err != nil || out.(map[string]any)["status"] != "processing" {
		t.Fatalf("transcript 202 = %#v, %v", out, err)
	}

	executor := newDemodeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"denied demodesk-secret"}}`)
	})

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "demodesk.get_recording", Input: map[string]any{}, Credentials: demodeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "demodesk.list_users", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "demodesk.unknown", Credentials: demodeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "demodesk.list_users", Credentials: demodeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "demodesk-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
