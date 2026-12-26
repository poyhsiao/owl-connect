package geo

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const aerisweatherTestCredentials = `{"apiKey":"test-secret","clientId":"test-client"}`

func aerisweatherTestExecutor(t *testing.T, handler http.HandlerFunc) *aerisweatherExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAerisweatherExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func aerisweatherExecute(executor *aerisweatherExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAerisweatherActions(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	executor := aerisweatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.Query()
		switch {
		case r.URL.Path == "/places/98109":
			_, _ = io.WriteString(w, `{"success":true,"response":{"loc":{"long":-122.3},"place":{"name":"Seattle"},"profile":{"tz":"America/Los_Angeles"}}}`)
		case r.URL.Path == "/observations/KSEA":
			_, _ = io.WriteString(w, `{"success":true,"response":{"id":"KSEA","dataSource":"station","loc":{},"place":{},"profile":{},"ob":{"tempC":10}}}`)
		case r.URL.Path == "/forecasts/KSEA":
			_, _ = io.WriteString(w, `{"success":true,"response":[{"loc":{},"interval":"day","place":{},"periods":[{"timestamp":1}]}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := aerisweatherExecute(executor, "aerisweather.get_place", map[string]any{
		"location": "98109",
		"fields":   []any{"place.name", "ob.tempC"},
	}, aerisweatherTestCredentials)
	if err != nil {
		t.Fatalf("get_place: %v", err)
	}
	if lastPath != "/places/98109" || lastQuery.Get("client_id") != "test-client" || lastQuery.Get("client_secret") != "test-secret" {
		t.Fatalf("request = %s?%v", lastPath, lastQuery)
	}
	if lastQuery.Get("fields") != "place.name,ob.tempC" {
		t.Fatalf("fields = %q", lastQuery.Get("fields"))
	}
	place := out.(map[string]any)["place"].(map[string]any)
	if place["place"].(map[string]any)["name"] != "Seattle" {
		t.Fatalf("place = %#v", place)
	}

	out, err = aerisweatherExecute(executor, "aerisweather.get_observation", map[string]any{"location": "KSEA"}, aerisweatherTestCredentials)
	if err != nil {
		t.Fatalf("get_observation: %v", err)
	}
	observation := out.(map[string]any)["observation"].(map[string]any)
	if observation["id"] != "KSEA" || observation["observation"].(map[string]any)["tempC"] != float64(10) {
		t.Fatalf("observation = %#v", observation)
	}

	out, err = aerisweatherExecute(executor, "aerisweather.get_forecast", map[string]any{
		"location":    "KSEA",
		"filter":      "day",
		"limit":       float64(2),
		"periodLimit": float64(3),
	}, aerisweatherTestCredentials)
	if err != nil {
		t.Fatalf("get_forecast: %v", err)
	}
	if lastQuery.Get("filter") != "day" || lastQuery.Get("limit") != "2" || lastQuery.Get("plimit") != "3" {
		t.Fatalf("query = %v", lastQuery)
	}
	forecasts := out.(map[string]any)["forecasts"].([]any)
	if len(forecasts) != 1 || forecasts[0].(map[string]any)["interval"] != "day" {
		t.Fatalf("forecasts = %#v", forecasts)
	}
}

func TestAerisweatherInputErrors(t *testing.T) {
	t.Parallel()
	executor := aerisweatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"aerisweather.get_place", map[string]any{}},
		{"aerisweather.get_observation", map[string]any{"location": "  "}},
		{"aerisweather.get_forecast", map[string]any{"location": "KSEA", "limit": "two"}},
	} {
		_, err := aerisweatherExecute(executor, test.action, test.input, aerisweatherTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := aerisweatherExecute(executor, "aerisweather.unknown", map[string]any{"location": "KSEA"}, aerisweatherTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAerisweatherUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"error":{"description":"slow down"}}`, "rate_limited"},
		{http.StatusBadRequest, `{"error":{"description":"bad"}}`, "provider_error"},
		{http.StatusInternalServerError, `{"error":{"description":"boom"}}`, "provider_error"},
		{http.StatusOK, `{"success":false,"error":{"description":"invalid"}}`, "provider_error"},
		{http.StatusOK, `{"success":true,"response":[]}`, "provider_error"},
		{http.StatusOK, `[]`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		executor := aerisweatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := aerisweatherExecute(executor, "aerisweather.get_place", map[string]any{"location": "98109"}, aerisweatherTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAerisweatherCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := aerisweatherTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"key"}`, `{"apiKey":"key","clientId":"  "}`} {
		_, err := aerisweatherExecute(executor, "aerisweather.get_place", map[string]any{"location": "98109"}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
