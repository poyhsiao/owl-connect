package productivity

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const lightspeedVTTestCredentials = `{"apiKey":"lsv-key","apiSecret":"lsv-secret"}`

func newLightspeedVTTestExecutor(t *testing.T, handler http.HandlerFunc) *lightspeedVTExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLightspeedVTExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLightspeedVTActions(t *testing.T) {
	t.Parallel()

	executor := newLightspeedVTTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("lsv-key:lsv-secret"))
		if r.Header.Get("authorization") != want {
			t.Errorf("authorization=%q want %q", r.Header.Get("authorization"), want)
		}
		switch r.URL.Path {
		case "/users":
			if r.URL.Query().Get("email") != "a@example.com" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"id":"u1"}]`)
		case "/users/u1":
			_, _ = io.WriteString(w, `{"id":"u1"}`)
		case "/courses":
			_, _ = io.WriteString(w, `[{"id":"c1"}]`)
		case "/courses/c1":
			_, _ = io.WriteString(w, `{"id":"c1"}`)
		case "/locations":
			_, _ = io.WriteString(w, `[{"id":"loc1"}]`)
		case "/locations/loc1":
			_, _ = io.WriteString(w, `{"id":"loc1"}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{
		"lightspeed_vt.list_users", "lightspeed_vt.get_user", "lightspeed_vt.list_courses",
		"lightspeed_vt.get_course", "lightspeed_vt.list_locations", "lightspeed_vt.get_location",
	} {
		input := map[string]any{}
		switch action {
		case "lightspeed_vt.list_users":
			input["email"] = "a@example.com"
		case "lightspeed_vt.get_user":
			input["userId"] = "u1"
		case "lightspeed_vt.get_course":
			input["courseId"] = "c1"
		case "lightspeed_vt.get_location":
			input["locationId"] = "loc1"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: lightspeedVTTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLightspeedVTValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLightspeedVTTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"bad lsv-key lsv-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lightspeed_vt.get_user", Credentials: lightspeedVTTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lightspeed_vt.list_users", Credentials: `{"apiKey":"k"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lightspeed_vt.list_users", Credentials: lightspeedVTTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	derived := base64.StdEncoding.EncodeToString([]byte("lsv-key:lsv-secret"))
	for _, secret := range []string{"lsv-key", "lsv-secret", derived} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("secret %q leaked in %v", secret, err)
		}
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
