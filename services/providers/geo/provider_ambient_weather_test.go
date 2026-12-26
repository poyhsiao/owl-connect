package geo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

func ambientWeatherTestExecutor(t *testing.T, handler http.HandlerFunc) *ambientWeatherExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAmbientWeatherExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func ambientWeatherExecute(executor *ambientWeatherExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAmbientWeatherExecutorListDevices(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := ambientWeatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/devices" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `[{"macAddress":"AA:BB","info":{"name":"Station"},"lastData":{"dateutc":1},"extra":"ignored"}]`)
	})

	out, err := ambientWeatherExecute(executor, "ambient_weather.list_devices", nil, `{"apiKey":"key","applicationKey":"app"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("apiKey") != "key" || lastQuery.Get("applicationKey") != "app" {
		t.Fatalf("query = %v", lastQuery)
	}
	device := out.(map[string]any)["devices"].([]any)[0].(map[string]any)
	if device["macAddress"] != "AA:BB" {
		t.Fatalf("device = %#v", device)
	}
	if _, exists := device["extra"]; exists {
		t.Fatalf("device kept an unnormalized field: %#v", device)
	}
}

func TestAmbientWeatherExecutorLatestAndHistory(t *testing.T) {
	t.Parallel()
	var recordsQuery url.Values
	executor := ambientWeatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/devices":
			_, _ = io.WriteString(w, `[{"macAddress":"AA:BB","info":{"name":"Station"},"lastData":{}}]`)
		case "/v1/devices/AA:BB":
			recordsQuery = r.URL.Query()
			_, _ = io.WriteString(w, `[{"dateutc":1700000000000,"date":"2026-01-01"}]`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	latest, err := ambientWeatherExecute(executor, "ambient_weather.get_latest_device_data", map[string]any{"macAddress": "AA:BB"}, `{"apiKey":"key","applicationKey":"app"}`)
	if err != nil {
		t.Fatalf("execute latest: %v", err)
	}
	if recordsQuery.Get("limit") != "1" {
		t.Fatalf("latest query = %v", recordsQuery)
	}
	if latest.(map[string]any)["record"].(map[string]any)["dateutc"] != float64(1700000000000) {
		t.Fatalf("latest = %#v", latest)
	}

	endDate := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	history, err := ambientWeatherExecute(executor, "ambient_weather.get_device_history", map[string]any{
		"macAddress": "AA:BB",
		"limit":      10,
		"endDate":    endDate.Format(time.RFC3339),
	}, `{"apiKey":"key","applicationKey":"app"}`)
	if err != nil {
		t.Fatalf("execute history: %v", err)
	}
	if recordsQuery.Get("limit") != "10" || recordsQuery.Get("endDate") != strconv.FormatInt(endDate.UnixMilli(), 10) {
		t.Fatalf("history query = %v", recordsQuery)
	}
	if records := history.(map[string]any)["records"].([]any); len(records) != 1 {
		t.Fatalf("history = %#v", history)
	}
}

func TestAmbientWeatherExecutorDeviceResolution(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		devices     string
		input       map[string]any
		credentials string
		code        string
	}{
		{"explicit unknown", `[{"macAddress":"AA:BB"}]`, map[string]any{"macAddress": "CC:DD"}, `{"apiKey":"key","applicationKey":"app"}`, "provider_error"},
		{"multiple without mac", `[{"macAddress":"AA:BB"},{"macAddress":"CC:DD"}]`, map[string]any{}, `{"apiKey":"key","applicationKey":"app"}`, "invalid_input"},
		{"no devices", `[]`, map[string]any{}, `{"apiKey":"key","applicationKey":"app"}`, "invalid_input"},
		{"configured default", `[{"macAddress":"AA:BB"},{"macAddress":"CC:DD"}]`, map[string]any{}, `{"apiKey":"key","applicationKey":"app","defaultDeviceMacAddress":"CC:DD"}`, ""},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := ambientWeatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/devices":
					_, _ = io.WriteString(w, test.devices)
				case "/v1/devices/CC:DD":
					_, _ = io.WriteString(w, `[{"dateutc":1}]`)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			})

			_, err := ambientWeatherExecute(executor, "ambient_weather.get_latest_device_data", test.input, test.credentials)
			if test.code == "" {
				if err != nil {
					t.Fatalf("execute: %v", err)
				}

				return
			}
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAmbientWeatherExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := ambientWeatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/devices":
			_, _ = io.WriteString(w, `[{"macAddress":"AA:BB"}]`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	for _, input := range []map[string]any{
		{"limit": "ten"},
		{"endDate": "not-a-date"},
		{"endDate": 1.5},
	} {
		_, err := ambientWeatherExecute(executor, "ambient_weather.get_device_history", input, `{"apiKey":"key","applicationKey":"app"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := ambientWeatherExecute(executor, "ambient_weather.unknown", nil, `{"apiKey":"key","applicationKey":"app"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAmbientWeatherExecutorStatusErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{http.StatusForbidden, `{"error":"forbidden"}`, "provider_error"},
		{http.StatusTooManyRequests, `{"description":"slow down"}`, "rate_limited"},
		{http.StatusInternalServerError, `plain text`, "provider_error"},
	}
	for _, test := range tests {
		test := test
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()
			executor := ambientWeatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := ambientWeatherExecute(executor, "ambient_weather.list_devices", nil, `{"apiKey":"key","applicationKey":"app"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAmbientWeatherExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		body   string
		action string
	}{
		{`{}`, "ambient_weather.list_devices"},
		{`[{"info":{}}]`, "ambient_weather.list_devices"},
		{`[1]`, "ambient_weather.get_device_history"},
	}
	for _, test := range tests {
		executor := ambientWeatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, test.body)
		})

		_, err := ambientWeatherExecute(executor, test.action, nil, `{"apiKey":"key","applicationKey":"app"}`)
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}
}

func TestAmbientWeatherExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := ambientWeatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  ","applicationKey":"app"}`, `{"apiKey":"key"}`, `{"apiKey":"key","applicationKey":"  "}`} {
		_, err := ambientWeatherExecute(executor, "ambient_weather.list_devices", nil, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
