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

func TestHotspotsystemActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "hs-key"
	seen := map[string]url.Values{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("sn-apikey"); got != secret {
			t.Errorf("sn-apikey = %q", got)
		}
		seen[r.URL.Path] = r.URL.Query()
		w.Header().Set("Link", `<https://api.hotspotsystem.com/v2.0/locations?limit=10&offset=0>; rel="self", <https://api.hotspotsystem.com/v2.0/locations?limit=10&offset=10>; rel="next"`)
		switch r.URL.Path {
		case "/me":
			_, _ = w.Write([]byte(`{"userId":42,"operator":"Acme"}`))
		case "/locations/options":
			_, _ = w.Write([]byte(`{"items":[{"id":"l1","name":"Cafe"}]}`))
		default:
			_, _ = w.Write([]byte(`{"items":[{"id":"1","name":"Alice","email":"a@b.c"}]}`))
		}
	})
	executor := NewHotspotsystemExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hotspotsystem.get_current_owner", Credentials: creds,
	})
	if err != nil {
		t.Fatalf("get_current_owner: %v", err)
	}
	if out.(map[string]any)["owner"].(map[string]any)["operator"] != "Acme" {
		t.Fatalf("out = %#v", out)
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"list_locations", map[string]any{"limit": 10, "offset": 0}, "locations"},
		{"list_location_options", map[string]any{}, "locationOptions"},
		{"list_customers", map[string]any{}, "customers"},
		{"list_location_customers", map[string]any{"locationId": "l1"}, "customers"},
		{"list_subscribers", map[string]any{}, "subscribers"},
		{"list_location_subscribers", map[string]any{"locationId": "l1"}, "subscribers"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hotspotsystem." + tc.action, Credentials: creds, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Errorf("%s missing %s", tc.action, tc.key)
		}
	}
	if seen["/locations"].Get("limit") != "10" {
		t.Fatalf("query = %v", seen["/locations"])
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"list_location_customers", map[string]any{}},
		{"list_location_subscribers", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hotspotsystem." + tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hotspotsystem.get_current_owner"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hotspotsystem.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHotspotsystemErrorRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hs-echo-key"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Bad ` + secret + `"}`))
	})
	executor := NewHotspotsystemExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hotspotsystem.get_current_owner", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
