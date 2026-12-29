package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const doubaoSpeechCredentials = `{"apiKey":"doubao-secret"}`

func newDoubaoSpeechTestExecutor(t *testing.T, handler http.HandlerFunc) *DoubaoSpeechExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DoubaoSpeechExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDoubaoSpeechActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		action     string
		input      map[string]any
		path       string
		resourceID string
		body       map[string]any
		statusCode string
		status     int
		payload    string
		check      func(*testing.T, map[string]any)
	}{
		{
			name: "submit tts", action: "doubao_speech.submit_tts",
			input: map[string]any{"text": "hello", "voice": "BV700_V2_streaming", "format": "mp3"},
			path:  "/tts/submit", resourceID: "seed-tts-2.0",
			body: map[string]any{"req_params": map[string]any{
				"text": "hello", "speaker": "BV700_V2_streaming", "audio_params": map[string]any{"format": "mp3"},
			}},
			payload: `{"code":20000000,"data":{"task_id":"t1"}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["taskId"] != "t1" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "get tts processing", action: "doubao_speech.get_tts", input: map[string]any{"taskId": "t1"},
			path: "/tts/query", resourceID: "seed-tts-2.0", body: map[string]any{"task_id": "t1"},
			payload: `{"code":20000000,"data":{"task_status":1}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["state"] != "processing" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "get tts succeeded", action: "doubao_speech.get_tts", input: map[string]any{"taskId": "t1"},
			path: "/tts/query", resourceID: "seed-tts-2.0", body: map[string]any{"task_id": "t1"},
			payload: `{"code":20000000,"data":{"task_status":2,"audio_url":"https://audio","url_expire_time":100,"req_text_length":5,"synthesize_text_length":5}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["state"] != "succeeded" || out["audioUrl"] != "https://audio" || out["urlExpiresAt"] != 100 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "submit stt", action: "doubao_speech.submit_stt",
			input: map[string]any{"audioUrl": "https://audio/in.mp3", "format": "mp3", "language": "zh-CN", "enableSpeakerInfo": true},
			path:  "/auc/bigmodel/submit", resourceID: "volc.seedasr.auc",
			body: map[string]any{
				"user":  map[string]any{"uid": "oomol-connector"},
				"audio": map[string]any{"url": "https://audio/in.mp3", "format": "mp3"},
				"request": map[string]any{
					"model_name": "bigmodel", "enable_itn": true, "enable_punc": true, "enable_ddc": true,
					"show_utterances": true, "enable_speaker_info": true, "language": "zh-CN",
				},
			},
			statusCode: "20000000", payload: `{}`,
			check: func(t *testing.T, out map[string]any) {
				if out["taskId"] == "" || out["taskId"] == nil {
					t.Fatalf("taskId = %#v", out["taskId"])
				}
			},
		},
		{
			name: "get stt processing", action: "doubao_speech.get_stt", input: map[string]any{"taskId": "t1"},
			path: "/auc/bigmodel/query", resourceID: "volc.seedasr.auc", body: map[string]any{},
			statusCode: "20000001", payload: `{}`,
			check: func(t *testing.T, out map[string]any) {
				if out["state"] != "processing" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "get stt succeeded", action: "doubao_speech.get_stt", input: map[string]any{"taskId": "t1"},
			path: "/auc/bigmodel/query", resourceID: "volc.seedasr.auc", body: map[string]any{},
			statusCode: "20000000",
			payload:    `{"result":{"text":"hello world","utterances":[{"text":"hello","start_time":0,"end_time":100}]},"audio_info":{"duration":200}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["state"] != "succeeded" || out["text"] != "hello world" || out["duration"] != 200 {
					t.Fatalf("out = %#v", out)
				}
				if utterances := out["utterances"].([]any); len(utterances) != 1 {
					t.Fatalf("utterances = %#v", utterances)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDoubaoSpeechTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.path)
				}
				if r.Header.Get("x-api-key") != "doubao-secret" || r.Header.Get("x-api-resource-id") != tc.resourceID || r.Header.Get("x-api-request-id") == "" {
					t.Errorf("headers = %#v", r.Header)
				}
				if tc.statusCode != "" {
					w.Header().Set("x-api-status-code", tc.statusCode)
				}
				var got, want any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Errorf("decode: %v", err)
				}
				want = tc.body
				gotJSON, _ := json.Marshal(got)
				wantJSON, _ := json.Marshal(want)
				if string(gotJSON) != string(wantJSON) {
					t.Errorf("body = %s, want %s", gotJSON, wantJSON)
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.status != 0 {
					w.WriteHeader(tc.status)
				}
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: doubaoSpeechCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDoubaoSpeechValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDoubaoSpeechTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tts/submit" {
			w.Header().Set("x-api-status-code", "55000031")
			w.Header().Set("x-api-message", "rate limited doubao-secret")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":40000001,"message":"bad doubao-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"doubao_speech.submit_tts", nil},
		{"doubao_speech.get_tts", nil},
		{"doubao_speech.submit_stt", map[string]any{"audioUrl": "https://a"}},
		{"doubao_speech.get_stt", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: doubaoSpeechCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "doubao_speech.get_tts", Credentials: credentials, Input: map[string]any{"taskId": "t1"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "doubao_speech.submit_tts", Credentials: doubaoSpeechCredentials,
		Input: map[string]any{"text": "hi", "voice": "v"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "doubao-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "doubao_speech.get_tts", Credentials: doubaoSpeechCredentials, Input: map[string]any{"taskId": "t1"},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	if strings.Contains(err.Error(), "doubao-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "doubao_speech.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
