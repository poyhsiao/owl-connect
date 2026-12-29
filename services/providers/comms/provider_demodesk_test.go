package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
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
		want                 map[string]any
	}{
		{
			action: "demodesk.get_current_user", method: http.MethodGet, path: "/me",
			response: `{"data":{"id":"1","email":"ada@example.com","role":"user"}}`,
			want:     map[string]any{"user": map[string]any{"id": "1", "email": "ada@example.com", "role": "user"}},
		},
		{
			action: "demodesk.list_users", method: http.MethodGet, path: "/users",
			input:     map[string]any{"search": "ada", "limit": float64(5)},
			wantQuery: map[string]string{"search": "ada", "limit": "5"},
			response:  `{"data":[{"id":"1","email":"ada@example.com"}],"meta":{"hasNext":true,"limit":5,"nextCursor":"c2"}}`,
			want: map[string]any{
				"users": []any{map[string]any{"id": "1", "email": "ada@example.com"}},
				"meta":  map[string]any{"hasNext": true, "limit": float64(5), "nextCursor": "c2"},
			},
		},
		{
			action: "demodesk.list_recordings", method: http.MethodGet, path: "/recordings",
			input:     map[string]any{"filters": map[string]any{"status": []any{"done"}}},
			wantQuery: map[string]string{"filter[status][]": "done"},
			response:  `{"data":[{"recordingToken":"t1","status":"ready"}],"meta":{"hasNext":false,"limit":50,"nextCursor":null}}`,
			want: map[string]any{
				"recordings": []any{map[string]any{"recordingToken": "t1", "status": "ready"}},
				"meta":       map[string]any{"hasNext": false, "limit": float64(50), "nextCursor": nil},
			},
		},
		{
			action: "demodesk.get_recording", method: http.MethodGet, path: "/recordings/t1",
			input:    map[string]any{"token": "t1"},
			response: `{"data":{"recordingToken":"t1","status":"ready"}}`,
			want:     map[string]any{"recording": map[string]any{"recordingToken": "t1", "status": "ready"}},
		},
		{
			action: "demodesk.get_recording_transcript", method: http.MethodGet, path: "/recordings/t1/transcript",
			input:     map[string]any{"token": "t1", "lang": "en", "format": "json"},
			wantQuery: map[string]string{"lang": "en", "format": "json"},
			response:  `{"data":{"language":"en","paragraphs":[{"startInSeconds":0,"endInSeconds":2,"speaker":{"displayName":"Ada"},"sentences":[{"startInSeconds":0,"endInSeconds":2,"text":"hi"}]}]}}`,
			want: map[string]any{
				"status": "ready",
				"transcript": map[string]any{
					"language": "en",
					"paragraphs": []any{map[string]any{
						"startInSeconds": float64(0), "endInSeconds": float64(2),
						"speaker":   map[string]any{"displayName": "Ada"},
						"sentences": []any{map[string]any{"startInSeconds": float64(0), "endInSeconds": float64(2), "text": "hi"}},
					}},
				},
				"text": nil, "error": nil,
			},
		},
		{
			action: "demodesk.batch_get_recording_transcripts", method: http.MethodPost, path: "/transcripts/batch",
			input:    map[string]any{"recordingTokens": []any{"t1", "t2"}, "lang": "en"},
			wantBody: true,
			response: `{"data":[{"recordingToken":"t1","status":"ready","transcript":{"language":"en","text":"hi"}}],"meta":{"requestedCount":2}}`,
			want: map[string]any{
				"results": []any{map[string]any{
					"recordingToken": "t1", "status": "ready",
					"transcript": map[string]any{"language": "en", "text": "hi"},
				}},
				"meta": map[string]any{"requestedCount": float64(2)},
			},
		},
		{
			action: "demodesk.list_recording_summaries", method: http.MethodGet, path: "/recordings/t1/summaries",
			input:    map[string]any{"token": "t1"},
			response: `{"data":[{"summaryId":"s1","content":"Good"}]}`,
			want:     map[string]any{"summaries": []any{map[string]any{"summaryId": "s1", "content": "Good"}}},
		},
		{
			action: "demodesk.list_recording_scorecards", method: http.MethodGet, path: "/recordings/t1/scorecards",
			input:    map[string]any{"token": "t1"},
			response: `{"data":[{"scorecardId":"sc1","score":9}]}`,
			want:     map[string]any{"scorecards": []any{map[string]any{"scorecardId": "sc1", "score": float64(9)}}},
		},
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
			if !ok {
				t.Fatalf("payload = %#v", out)
			}
			for key, value := range tc.want {
				if !reflect.DeepEqual(payload[key], value) {
					t.Errorf("%s[%q] = %#v, want %#v", tc.action, key, payload[key], value)
				}
			}
		})
	}
}

func TestDemodeskMissingMeta(t *testing.T) {
	t.Parallel()

	for _, response := range []string{`{"data":[]}`, `{"data":[],"meta":null}`, `{"data":[],"meta":[]}`} {
		executor := newDemodeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, response)
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "demodesk.list_users", Credentials: demodeskTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, "provider_error")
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
