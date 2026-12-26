package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const anyapiTestCredentials = `{"apiKey":"test-key"}`

var anyapiUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func newAnyapiTestExecutor(t *testing.T, handler http.HandlerFunc) *anyapiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAnyapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAnyapiRunOperation(t *testing.T) {
	t.Parallel()

	var method, path, apiKey, idempotencyKey string
	var body map[string]any
	executor := newAnyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		apiKey, idempotencyKey = r.Header.Get("X-API-Key"), r.Header.Get("Idempotency-Key")
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Idempotency-Replayed", "false")
		w.Header().Set("X-Anyapi-Request-Id", "upstream-1")
		_, _ = io.WriteString(w, `{"found":true,"data":{"name":"Song"},"provider":"AnyAPI","costUsd":0.01,"items":1,"replayed":false}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "anyapi.spotify_track",
		Input: map[string]any{
			"id":             "track-1",
			"requestOptions": map[string]any{"max_items": float64(5), "summary": true},
		},
		Credentials: anyapiTestCredentials,
	})
	if err != nil {
		t.Fatalf("spotify_track: %v", err)
	}
	if method != http.MethodPost || path != "/v1/run/spotify.track" || apiKey != "test-key" {
		t.Fatalf("request = %s %s key %q", method, path, apiKey)
	}
	if !anyapiUUIDPattern.MatchString(idempotencyKey) {
		t.Fatalf("idempotency key = %q", idempotencyKey)
	}
	if body["id"] != "track-1" || body["requestOptions"] != nil {
		t.Fatalf("body = %#v", body)
	}
	payload := out.(map[string]any)
	if payload["found"] != true || payload["requestId"] != "upstream-1" || payload["idempotencyKey"] != idempotencyKey {
		t.Fatalf("payload = %#v", payload)
	}
	if payload["idempotencyReplayed"] != false {
		t.Fatalf("idempotencyReplayed = %#v", payload["idempotencyReplayed"])
	}
}

func TestAnyapiRunOperationWithRequestOptions(t *testing.T) {
	t.Parallel()

	var query, idempotencyKey string
	executor := newAnyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query, idempotencyKey = r.URL.RawQuery, r.Header.Get("Idempotency-Key")
		w.Header().Set("Idempotency-Replayed", "true")
		_, _ = io.WriteString(w, `{"found":true,"provider":"AnyAPI","costUsd":0,"items":0,"replayed":true}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "anyapi.yelp_search",
		Input: map[string]any{
			"term":           "coffee",
			"requestOptions": map[string]any{"idempotencyKey": "key-1", "fields": "name", "jq": ".data"},
		},
		Credentials: anyapiTestCredentials,
	})
	if err != nil {
		t.Fatalf("yelp_search: %v", err)
	}
	if idempotencyKey != "key-1" {
		t.Fatalf("idempotency key = %q", idempotencyKey)
	}
	if query != "fields=name&jq=.data" {
		t.Fatalf("query = %s", query)
	}
	if out.(map[string]any)["idempotencyReplayed"] != true {
		t.Fatalf("payload = %#v", out)
	}
}

func TestAnyapiDurableOperation(t *testing.T) {
	t.Parallel()

	var prefer string
	var status int
	var payload string
	executor := newAnyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		prefer = r.Header.Get("Prefer")
		w.Header().Set("X-Anyapi-Request-Id", "req-header")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, payload)
	})

	status, payload = http.StatusAccepted, `{"requestId":"req-1","sku":"email_verification.bounceban","status":"queued","createdAt":"2026-12-23T00:00:00Z"}`
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anyapi.email_verification_bounceban",
		Input:       map[string]any{"email": "a@example.com"},
		Credentials: anyapiTestCredentials,
	})
	if err != nil {
		t.Fatalf("durable accepted: %v", err)
	}
	if prefer != "respond-async" {
		t.Fatalf("Prefer = %q", prefer)
	}
	if out.(map[string]any)["requestId"] != "req-1" || out.(map[string]any)["idempotencyKey"] == "" {
		t.Fatalf("accepted payload = %#v", out)
	}

	status, payload = http.StatusOK, `{"found":true,"provider":"AnyAPI","costUsd":0,"items":1,"replayed":false}`
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anyapi.email_verification_bounceban",
		Input:       map[string]any{"email": "a@example.com"},
		Credentials: anyapiTestCredentials,
	})
	if err != nil {
		t.Fatalf("durable completed: %v", err)
	}
	completed := out.(map[string]any)
	if completed["status"] != "succeeded" || completed["requestId"] != "req-header" || completed["sku"] != "email_verification.bounceban" {
		t.Fatalf("completed payload = %#v", completed)
	}
	if completed["result"].(map[string]any)["found"] != true {
		t.Fatalf("result = %#v", completed["result"])
	}
}

func TestAnyapiSupportActions(t *testing.T) {
	t.Parallel()

	executor := newAnyapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/balance":
			_, _ = io.WriteString(w, `{"usd":12.5}`)
		case "/v1/requests/req-1":
			_, _ = io.WriteString(w, `{"requestId":"req-1","sku":"x","status":"succeeded","createdAt":"now"}`)
		case "/v1/results/res-1":
			if r.URL.Query().Get("summary") != "true" || r.URL.Query().Get("max_items") != "3" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"output":{"data":[]},"provider":"AnyAPI","costUsd":0,"items":0,"replayed":true}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "anyapi.get_balance", Credentials: anyapiTestCredentials})
	if err != nil || out.(map[string]any)["usd"] != 12.5 {
		t.Fatalf("get_balance = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "anyapi.get_request", Input: map[string]any{"requestId": "req-1"}, Credentials: anyapiTestCredentials})
	if err != nil || out.(map[string]any)["status"] != "succeeded" {
		t.Fatalf("get_request = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "anyapi.get_result", Input: map[string]any{"resultId": "res-1", "summary": true, "max_items": float64(3)}, Credentials: anyapiTestCredentials})
	if err != nil || out.(map[string]any)["replayed"] != true {
		t.Fatalf("get_result = %#v, %v", out, err)
	}
}

func TestAnyapiErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newAnyapiTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	for name, test := range map[string]struct {
		status int
		body   string
		code   string
	}{
		"unauthorized":     {http.StatusUnauthorized, `{"error":"nope"}`, "provider_error"},
		"upstream failure": {http.StatusInternalServerError, `{"error":"boom"}`, "provider_error"},
		"rate limited":     {http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		"invalid json":     {http.StatusOK, `<html>`, "provider_error"},
	} {
		t.Run(name, func(t *testing.T) {
			status, body = test.status, test.body
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "anyapi.spotify_track",
				Input:       map[string]any{"id": "x"},
				Credentials: anyapiTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAnyapiInvalidInputAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newAnyapiTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anyapi.get_request",
		Credentials: anyapiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anyapi.spotify_track",
		Input:       map[string]any{"id": make(chan int)},
		Credentials: anyapiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for name, credentials := range map[string]string{
		"missing": ``,
		"invalid": `{"apiKey":""}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "anyapi.get_balance",
				Credentials: credentials,
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		})
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anyapi.unknown",
		Credentials: anyapiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
