package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const lifxTestCredentials = `{"apiKey":"lifx-secret"}`

func newLifxTestExecutor(t *testing.T, handler http.HandlerFunc) *lifxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLifxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLifxActions(t *testing.T) {
	t.Parallel()

	executor := newLifxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer lifx-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch {
		case r.URL.Path == "/lights/all" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id":"l1","label":"Desk"}]`)
		case r.URL.Path == "/lights/selector:desk/state":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["power"] != "on" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"results":[{"id":"l1","status":"ok"}]}`)
		case r.URL.Path == "/lights/all/toggle":
			_, _ = io.WriteString(w, `{"results":[{"id":"l1","status":"ok"}]}`)
		case r.URL.Path == "/lights/all/effects/off":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, ``)
		case r.URL.Path == "/scenes" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"uuid":"sc1","name":"Focus"}]`)
		case r.URL.Path == "/scenes/scene_id:sc1/activate":
			_, _ = io.WriteString(w, `{"results":[{"id":"l1","status":"ok"}]}`)
		case r.URL.Path == "/color":
			if r.URL.Query().Get("string") != "red" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"hue":0,"saturation":1,"brightness":1,"kelvin":3500}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, action := range []string{
		"lifx.list_lights", "lifx.set_state", "lifx.toggle_power", "lifx.turn_effects_off",
		"lifx.list_scenes", "lifx.activate_scene", "lifx.validate_color",
	} {
		input := map[string]any{}
		switch action {
		case "lifx.list_lights":
			input["selector"] = "all"
		case "lifx.set_state":
			input["selector"] = "selector:desk"
			input["power"] = "on"
		case "lifx.activate_scene":
			input["sceneUuid"] = "sc1"
		case "lifx.validate_color":
			input["color"] = "red"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: lifxTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLifxInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLifxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"lifx-secret leaked"}`)
	})

	for _, req := range []contract.ExecuteRequest{
		{ActionID: "lifx.validate_color", Credentials: lifxTestCredentials},
		{ActionID: "lifx.activate_scene", Credentials: lifxTestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lifx.list_scenes", Credentials: `{"apiKey":""}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lifx.list_scenes", Credentials: lifxTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lifx-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
