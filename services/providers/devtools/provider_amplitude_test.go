package devtools

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const amplitudeTestCredentials = `{"apiKey":"secret","apiKeyId":"key-id"}`

func newAmplitudeTestExecutor(t *testing.T, handler http.HandlerFunc) *amplitudeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAmplitudeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAmplitudeListEvents(t *testing.T) {
	t.Parallel()

	var path, authorization string
	executor := newAmplitudeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.Path, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"data":[{"value":"signup","totals":3}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "amplitude.list_events",
		Credentials: amplitudeTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_events: %v", err)
	}
	if path != "/api/2/events/list" {
		t.Fatalf("path = %s", path)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("key-id:secret"))
	if authorization != wantAuth {
		t.Fatalf("authorization = %q, want %q", authorization, wantAuth)
	}
	payload := out.(map[string]any)
	events := payload["events"].([]any)
	if len(events) != 1 || payload["raw"] == nil {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestAmplitudeGetEventSegmentation(t *testing.T) {
	t.Parallel()

	var query map[string][]string
	executor := newAmplitudeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":{"series":[[1,2]],"xValues":["2026-12-01"]}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "amplitude.get_event_segmentation",
		Input: map[string]any{
			"event":    map[string]any{"event_type": "signup"},
			"start":    "20261201",
			"end":      "20261202",
			"metric":   "uniques",
			"interval": float64(1),
			"segments": []any{map[string]any{"prop": "country"}},
		},
		Credentials: amplitudeTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_event_segmentation: %v", err)
	}
	if query["e"][0] != `{"event_type":"signup"}` || query["start"][0] != "20261201" || query["m"][0] != "uniques" || query["i"][0] != "1" {
		t.Fatalf("query = %#v", query)
	}
	if query["s"][0] != `[{"prop":"country"}]` {
		t.Fatalf("segments = %#v", query["s"])
	}
	result := out.(map[string]any)["result"].(map[string]any)
	if len(result["series"].([]any)) != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestAmplitudeUserActions(t *testing.T) {
	t.Parallel()

	executor := newAmplitudeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/2/usersearch":
			_, _ = io.WriteString(w, `{"matches":[{"amplitude_id":1}],"type":"match"}`)
		case "/api/2/useractivity":
			if r.URL.Query().Get("user") != "42" || r.URL.Query().Get("direction") != "latest" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"userData":{"user_id":"42"},"events":[{"event_type":"open"}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "amplitude.search_user",
		Input:       map[string]any{"user": "42"},
		Credentials: amplitudeTestCredentials,
	})
	if err != nil {
		t.Fatalf("search_user: %v", err)
	}
	if out.(map[string]any)["type"] != "match" {
		t.Fatalf("search_user payload = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "amplitude.get_user_activity",
		Input:       map[string]any{"user": "42", "direction": "latest"},
		Credentials: amplitudeTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_user_activity: %v", err)
	}
	payload := out.(map[string]any)
	if payload["userData"].(map[string]any)["user_id"] != "42" || len(payload["events"].([]any)) != 1 {
		t.Fatalf("get_user_activity payload = %#v", payload)
	}
}

func TestAmplitudeErrors(t *testing.T) {
	t.Parallel()

	var status int
	executor := newAmplitudeTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":"upstream says no"}`)
	})

	for name, test := range map[string]struct {
		status int
		code   string
	}{
		"unauthorized":     {http.StatusUnauthorized, "provider_error"},
		"upstream failure": {http.StatusInternalServerError, "provider_error"},
		"rate limited":     {http.StatusTooManyRequests, "rate_limited"},
	} {
		t.Run(name, func(t *testing.T) {
			status = test.status
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "amplitude.list_events",
				Credentials: amplitudeTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAmplitudeInvalidInputAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newAmplitudeTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "amplitude.get_event_segmentation",
		Input:       map[string]any{"event": map[string]any{"event_type": "x"}},
		Credentials: amplitudeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "amplitude.list_events",
		Input:       map[string]any{"dataResidency": "mars"},
		Credentials: amplitudeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for name, credentials := range map[string]string{
		"missing":   ``,
		"no key id": `{"apiKey":"secret"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "amplitude.list_events",
				Credentials: credentials,
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		})
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "amplitude.unknown",
		Credentials: amplitudeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
