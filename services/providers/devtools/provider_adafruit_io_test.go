package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const adafruitIOTestCredentials = `{"apiKey":"aio-key"}`

func newAdafruitIOTestExecutor(t *testing.T, handler http.HandlerFunc) *adafruitIOExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAdafruitIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAdafruitIOUserAndFeeds(t *testing.T) {
	t.Parallel()

	var apiKey string
	executor := newAdafruitIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("X-AIO-Key")
		switch r.URL.Path {
		case "/user":
			_, _ = io.WriteString(w, `{"id":1,"username":"alice","name":"Alice","time_zone":"UTC","created_at":"2026-01-01T00:00:00Z"}`)
		case "/alice/feeds":
			_, _ = io.WriteString(w, `[{"id":2,"key":"temp","name":"Temperature","history":true,"last_value":"21"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "adafruit_io.get_current_user",
		Credentials: adafruitIOTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if apiKey != "aio-key" {
		t.Fatalf("x-aio-key = %q", apiKey)
	}
	user := out.(map[string]any)["user"].(map[string]any)
	if user["username"] != "alice" || user["timeZone"] != "UTC" || user["color"] != nil {
		t.Fatalf("user = %#v", user)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "adafruit_io.list_feeds",
		Input:       map[string]any{"username": "alice"},
		Credentials: adafruitIOTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_feeds: %v", err)
	}
	feed := out.(map[string]any)["feeds"].([]any)[0].(map[string]any)
	if feed["key"] != "temp" || feed["history"] != true || feed["enabled"] != nil {
		t.Fatalf("feed = %#v", feed)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "adafruit_io.list_feeds",
		Credentials: adafruitIOTestCredentials,
	}); err != nil {
		t.Fatalf("list_feeds without username: %v", err)
	}
}

func TestAdafruitIOFeedData(t *testing.T) {
	t.Parallel()

	var query string
	var body map[string]any
	executor := newAdafruitIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			query = r.URL.RawQuery
			_, _ = io.WriteString(w, `[{"id":9,"value":"20","feed_id":2,"created_epoch":1700000000}]`)
		case http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = io.WriteString(w, `{"id":10,"value":"21","lat":1.5}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "adafruit_io.list_feed_data",
		Input: map[string]any{
			"username": "alice", "feedKey": "temp", "startTime": "2026-01-01T00:00:00Z",
			"limit": float64(5), "include": []any{"value", "lat", " "},
		},
		Credentials: adafruitIOTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_feed_data: %v", err)
	}
	if query != "include=value%2Clat&limit=5&start_time=2026-01-01T00%3A00%3A00Z" {
		t.Fatalf("query = %q", query)
	}
	point := out.(map[string]any)["data"].([]any)[0].(map[string]any)
	if point["id"] != "9" || point["value"] != "20" || point["feedId"] != float64(2) || point["lat"] != nil {
		t.Fatalf("point = %#v", point)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "adafruit_io.create_feed_data",
		Input: map[string]any{
			"username": "alice", "feedKey": "temp", "value": true, "createdAt": "2026-01-01T00:00:00Z",
			"lat": 1.5,
		},
		Credentials: adafruitIOTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_feed_data: %v", err)
	}
	if body["value"] != "true" || body["created_at"] != "2026-01-01T00:00:00Z" || body["lat"] != 1.5 {
		t.Fatalf("body = %#v", body)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "adafruit_io.create_feed_data",
		Input:       map[string]any{"username": "alice", "feedKey": "temp", "value": map[string]any{}},
		Credentials: adafruitIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	created := out.(map[string]any)["data"].(map[string]any)
	if created["id"] != "10" || created["lat"] != 1.5 {
		t.Fatalf("created = %#v", created)
	}
}

func TestAdafruitIOErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusNotFound
	executor := newAdafruitIOTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":"not found"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "adafruit_io.get_feed",
		Input:       map[string]any{"username": "alice", "feedKey": "missing"},
		Credentials: adafruitIOTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusNotFound)

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "adafruit_io.get_feed",
		Input:       map[string]any{"username": "alice", "feedKey": "missing"},
		Credentials: adafruitIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusUnauthorized
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "adafruit_io.get_feed",
		Input:       map[string]any{"username": "alice", "feedKey": "missing"},
		Credentials: adafruitIOTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAdafruitIOInvalidInputAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newAdafruitIOTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "adafruit_io.get_feed",
		Input:       map[string]any{"username": "alice"},
		Credentials: adafruitIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "adafruit_io.get_current_user",
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "adafruit_io.unknown",
		Credentials: adafruitIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
