package devtools

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestAppledbExecutorLookupsAndSearches(t *testing.T) {
	t.Parallel()
	var path, accept string
	calendar := `BEGIN:VCALENDAR
BEGIN:VEVENT
UID:APPLEDB;FIRMWARE;iOS;22A3354
DTSTART:20240916
SUMMARY:iOS 18.0 (22A3354)
DESCRIPTION:https://appledb.dev/firmware/iOS/18.0
END:VEVENT
BEGIN:VEVENT
UID:APPLEDB;FIRMWARE;iOS;22A3355
DTSTART:20240917
SUMMARY:iOS 18.0.1 (22A3355)
BEGIN:VALARM
SUMMARY:alarm only
END:VALARM
END:VEVENT
BEGIN:VEVENT
UID:APPLEDB;FIRMWARE;iOS;22A3356
DTSTART:20240918
SUMMARY:iOS 18.1 beta 1 (22B5000)
END:VEVENT
END:VCALENDAR`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		path, accept = r.URL.EscapedPath(), r.Header.Get("accept")
		switch r.URL.Path {
		case "/device/iPhone17,1.json":
			_, _ = io.WriteString(w, `{"key":"iPhone17,1","name":"iPhone 16 Pro","type":"iPhone"}`)
		case "/device/main.json":
			_, _ = io.WriteString(w, `[
				{"key":"iPhone17,2","name":"iPhone 16 Pro Max","type":"iPhone","identifier":["iPhone17,2"]},
				{"key":"iPhone17,1","name":"iPhone 16 Pro","type":"iPhone","identifier":["iPhone17,1"]},
				{"key":"iPad1,1","name":"iPad","type":"iPad"}
			]`)
		case "/ios/iOS;22A3354.json":
			_, _ = io.WriteString(w, `{"osStr":"iOS","version":"18.0","sources":[{"type":"ipsw"}]}`)
		case "/ios/iOS/main.ics":
			_, _ = io.WriteString(w, calendar)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	executor := NewAppledbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "appledb.get_device",
		Input:    map[string]any{"key": "iPhone17,1"},
	})
	if err != nil {
		t.Fatalf("get_device: %v", err)
	}
	if path != "/device/iPhone17%2C1.json" || accept != "application/json" {
		t.Fatalf("get_device request = %s %s", path, accept)
	}
	if out.(map[string]any)["name"] != "iPhone 16 Pro" {
		t.Fatalf("device = %#v", out)
	}

	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "../secret"}},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "appledb.search_devices",
		Input:    map[string]any{"query": "iphone", "type": "iPhone", "limit": 1},
	})
	if err != nil {
		t.Fatalf("search_devices: %v", err)
	}
	search := out.(map[string]any)
	devices := search["devices"].([]any)
	if len(devices) != 1 || devices[0].(map[string]any)["key"] != "iPhone17,1" {
		t.Fatalf("devices = %#v", devices)
	}
	if search["count"] != 1 || search["total_matches"] != 2 || search["truncated"] != true {
		t.Fatalf("search = %#v", search)
	}
	if path != "/device/main.json" {
		t.Fatalf("search path = %s", path)
	}

	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "appledb.search_devices", Input: map[string]any{"query": "iphone", "limit": 0}},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "appledb.get_os_build",
		Input:    map[string]any{"os": "iOS", "build": "22A3354"},
	})
	if err != nil {
		t.Fatalf("get_os_build: %v", err)
	}
	if path != "/ios/iOS%3B22A3354.json" {
		t.Fatalf("get_os_build path = %s", path)
	}
	if _, exists := out.(map[string]any)["sources"]; exists {
		t.Fatalf("sources not removed: %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "appledb.get_os_build",
		Input:    map[string]any{"os": "iOS", "build": "22A3354", "include_sources": true},
	})
	if err != nil || out.(map[string]any)["sources"] == nil {
		t.Fatalf("include_sources: %#v %v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "appledb.search_os_builds",
		Input:    map[string]any{"os_type": "iOS", "query": "18.0", "limit": 1},
	})
	if err != nil {
		t.Fatalf("search_os_builds: %v", err)
	}
	if path != "/ios/iOS/main.ics" || accept != "text/calendar" {
		t.Fatalf("search_os_builds request = %s %s", path, accept)
	}
	builds := out.(map[string]any)["builds"].([]any)
	if len(builds) != 1 || builds[0].(map[string]any)["build"] != "22A3355" {
		t.Fatalf("builds = %#v", builds)
	}
	if out.(map[string]any)["total_matches"] != 2 || out.(map[string]any)["truncated"] != true {
		t.Fatalf("search builds = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "appledb.search_os_builds",
		Input:    map[string]any{"os_type": "iOS", "query": "alarm"},
	})
	if err != nil || out.(map[string]any)["total_matches"] != 0 {
		t.Fatalf("nested alarm matched: %#v %v", out, err)
	}
}

func TestAppledbExecutorErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewAppledbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "appledb.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status = http.StatusNotFound
	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "missing"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusUnauthorized
	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "blocked"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusInternalServerError
	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "broken"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "appledb.get_device", Input: map[string]any{"key": "bad"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `{"not":"an array"}`
	_, err = executor.Execute(
		context.Background(),
		contract.ExecuteRequest{ActionID: "appledb.search_devices", Input: map[string]any{"query": "x"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
