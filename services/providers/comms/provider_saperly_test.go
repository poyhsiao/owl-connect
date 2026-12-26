package comms

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const saperlyTestCredentials = `{"apiKey":"sap-secret"}`

func newSaperlyTestExecutor(t *testing.T, handler http.HandlerFunc) *saperlyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSaperlyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSaperlyActions(t *testing.T) {
	t.Parallel()

	var audioUploaded bool
	executor := newSaperlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio.wav" {
			if got := r.Header.Get("Authorization"); got != "Bearer sap-secret" {
				t.Errorf("Authorization = %s", got)
			}
		}
		switch r.URL.Path {
		case "/audio.wav":
			_, _ = w.Write([]byte("RIFF-audio"))
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case "/workspaces/acme/members":
			_, _ = w.Write([]byte(`[{"id":"m1"}]`))
		case "/workspaces/acme/api-tokens":
			if r.Method == http.MethodPost {
				if r.Header.Get("Idempotency-Key") != "idem-1" {
					t.Errorf("Idempotency-Key = %s", r.Header.Get("Idempotency-Key"))
				}
				_, _ = w.Write([]byte(`{"token":"created"}`))
			} else {
				_, _ = w.Write([]byte(`[{"id":"k1"}]`))
			}
		case "/connections/c1":
			if r.Method == http.MethodPatch {
				_, _ = w.Write([]byte(`{"id":"c1","updated":true}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"c1"}`))
			}
		case "/messages":
			if r.URL.Query().Get("numberId") != "" {
				_, _ = w.Write([]byte(`[{"id":"msg1"}]`))
			} else {
				_, _ = w.Write([]byte(`{"id":"msg1"}`))
			}
		case "/calls/c1/recording":
			w.Header().Set("Location", "https://recordings.example.com/c1.mp3")
			w.WriteHeader(http.StatusFound)
		case "/calls/c1/transcript":
			_, _ = w.Write([]byte(`{"text":"hello"}`))
		case "/custom-voices":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart: %v", err)
			}
			if r.FormValue("name") != "Nova" || r.FormValue("language") != "en" {
				t.Errorf("form name = %q, language = %q", r.FormValue("name"), r.FormValue("language"))
			}
			if _, header, err := r.FormFile("audio"); err != nil {
				t.Errorf("audio: %v", err)
			} else if header.Filename != "audio.wav" {
				t.Errorf("audio filename = %s", header.Filename)
			}
			audioUploaded = true
			_, _ = w.Write([]byte(`{"id":"v1"}`))
		case "/usage":
			if r.URL.Query().Get("since") != "2026-01-01" {
				t.Errorf("since = %s", r.URL.Query().Get("since"))
			}
			_, _ = w.Write([]byte(`{"minutes":10}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	call := func(action string, input map[string]any) any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: saperlyTestCredentials, Input: input,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}

	if out := call("saperly.health", nil).(map[string]any); out["status"] != "ok" {
		t.Fatalf("health = %#v", out)
	}
	if out := call("saperly.list_workspace_members", map[string]any{"slug": "acme"}).(map[string]any); len(out["items"].([]any)) != 1 {
		t.Fatalf("list_workspace_members = %#v", out)
	}
	call("saperly.create_workspace_key", map[string]any{"slug": "acme", "name": "k", "scopes": []any{"read"}, "idempotencyKey": "idem-1"})
	call("saperly.get_connection", map[string]any{"id": "c1"})
	call("saperly.update_connection", map[string]any{"id": "c1", "label": "updated"})
	call("saperly.list_messages", map[string]any{"numberId": "n1"})
	if out := call("saperly.get_recording", map[string]any{"id": "c1"}).(map[string]any); out["downloadUrl"] != "https://recordings.example.com/c1.mp3" {
		t.Fatalf("get_recording = %#v", out)
	}
	if out := call("saperly.get_transcript", map[string]any{"id": "c1"}).(map[string]any); out["transcript"] == nil {
		t.Fatalf("get_transcript = %#v", out)
	}
	serverURL, _ := url.Parse(executor.baseURL)
	executor.sourceClient = &http.Client{Transport: rewriteHostTransport{target: serverURL, base: http.DefaultTransport}}
	call("saperly.create_custom_voice", map[string]any{"name": "Nova", "language": "en", "gender": "female", "audioUrl": "https://93.184.216.34/audio.wav"})
	if !audioUploaded {
		t.Fatal("create_custom_voice did not upload audio")
	}
	call("saperly.get_usage", map[string]any{"since": "2026-01-01"})
}

type rewriteHostTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (rt rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = rt.target.Scheme
	clone.URL.Host = rt.target.Host
	clone.Host = rt.target.Host
	return rt.base.RoundTrip(clone)
}

func TestSaperlyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSaperlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"_tag":"BadRequest","message":"bad sap-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saperly.health", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saperly.get_number", Credentials: saperlyTestCredentials, Input: map[string]any{"id": ".."},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saperly.update_connection", Credentials: saperlyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saperly.health", Credentials: saperlyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sap-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "saperly.unknown", Credentials: saperlyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
