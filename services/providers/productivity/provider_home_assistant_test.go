package productivity

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHomeAssistantRESTActionsAndValidation(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	const secret = "ha-token"
	seen := map[string]url.Values{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		seen[r.Method+" "+r.URL.Path] = r.URL.Query()
		switch {
		case r.URL.Path == "/api/template":
			_, _ = w.Write([]byte("Hello World"))
		case r.URL.Path == "/api/error_log":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		case r.Method == "POST" && r.URL.Path == "/api/config/core/check_config":
			_, _ = w.Write([]byte(`{"result":"valid","errors":null,"warnings":null}`))
		case strings.Contains(r.URL.Path, "script/config/bad-key"):
			w.WriteHeader(http.StatusNotFound)
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	})
	executor := NewHomeAssistantExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `","baseUrl":"https://ha.example.com"}`

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"get_config", map[string]any{}},
		{"list_states", map[string]any{}},
		{"get_state", map[string]any{"entityId": "light.kitchen"}},
		{"list_services", map[string]any{}},
		{"call_service", map[string]any{"domain": "light", "service": "turn_on", "returnResponse": true}},
		{"list_events", map[string]any{}},
		{"fire_event", map[string]any{"eventType": "custom_event"}},
		{"render_template", map[string]any{"template": "{{ 1 + 1 }}"}},
		{"get_history", map[string]any{"entityIds": []any{"light.kitchen"}, "minimalResponse": true}},
		{"get_logbook", map[string]any{"period": 2}},
		{"list_calendars", map[string]any{}},
		{"list_calendar_events", map[string]any{"entityId": "calendar.home", "start": "2026-01-01", "end": "2026-01-02"}},
		{"check_config", map[string]any{}},
		{"get_automation_config", map[string]any{"automationId": "automation.one"}},
		{"save_automation_config", map[string]any{"automationId": "automation.one", "config": map[string]any{"alias": "One"}}},
		{"delete_automation_config", map[string]any{"automationId": "automation.one"}},
		{"get_script_config", map[string]any{"scriptKey": "my_script"}},
		{"save_script_config", map[string]any{"scriptKey": "my_script", "config": map[string]any{"sequence": []any{}}}},
		{"delete_script_config", map[string]any{"scriptKey": "my_script"}},
		{"get_scene_config", map[string]any{"sceneId": "scene.movie"}},
		{"save_scene_config", map[string]any{"sceneId": "scene.movie", "config": map[string]any{"entities": map[string]any{}}}},
		{"delete_scene_config", map[string]any{"sceneId": "scene.movie"}},
	}
	for _, tc := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "home_assistant." + tc.action, Credentials: creds, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	if seen["GET /api/history/period"].Get("filter_entity_id") != "light.kitchen" || seen["GET /api/history/period"].Get("minimal_response") != "1" {
		t.Fatalf("history query = %v", seen["GET /api/history/period"])
	}
	if seen["POST /api/services/light/turn_on"].Get("return_response") != "true" {
		t.Fatalf("call_service query = %v", seen["POST /api/services/light/turn_on"])
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "home_assistant.get_error_log", Credentials: creds,
	})
	if err == nil || !strings.Contains(err.Error(), "file logging enabled") {
		t.Fatalf("error_log = %v", err)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"get_state", map[string]any{}},
		{"call_service", map[string]any{"domain": "light"}},
		{"get_history", map[string]any{"entityIds": []any{}}},
		{"get_script_config", map[string]any{"scriptKey": "Bad-Key"}},
		{"save_automation_config", map[string]any{"automationId": "a"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "home_assistant." + tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "home_assistant.get_config"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "home_assistant.get_config", Credentials: `{"apiKey":"k"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "home_assistant.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHomeAssistantUpstreamErrorAndRedaction(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	const secret = "ha-echo-secret"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Bad token ` + secret + `"}`))
	})
	executor := NewHomeAssistantExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "home_assistant.list_states", Credentials: `{"apiKey":"` + secret + `","baseUrl":"https://ha.example.com"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestHomeAssistantWebSocketActions(t *testing.T) {
	t.Setenv("OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK", "true")
	const secret = "ha-ws-secret"
	var commands []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websocket" || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		conn, ok := w.(http.Hijacker)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		raw, reader, err := conn.Hijack()
		if err != nil {
			return
		}
		defer raw.Close()
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		_, _ = raw.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(sum[:]) + "\r\n\r\n"))
		send := func(value any) {
			payload, _ := json.Marshal(value)
			frame := []byte{0x81, byte(len(payload))}
			frame = append(frame, payload...)
			_, _ = raw.Write(frame)
		}
		send(map[string]any{"type": "auth_required"})
		for {
			message, err := readClientFrame(reader.Reader)
			if err != nil {
				return
			}
			switch message["type"] {
			case "auth":
				if message["access_token"] != secret {
					send(map[string]any{"type": "auth_invalid", "message": "bad " + secret})
					return
				}
				send(map[string]any{"type": "auth_ok"})
			case "ping":
				send(map[string]any{"type": "pong"})
			default:
				commands = append(commands, message)
				typeName, _ := message["type"].(string)
				result := any(map[string]any{"ok": true})
				if typeName == "validate_config" {
					result = map[string]any{"valid": true}
				}
				send(map[string]any{"id": message["id"], "type": "result", "success": true, "result": result})
			}
		}
	}))
	t.Cleanup(server.Close)

	executor := NewHomeAssistantExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `","baseUrl":"https://ha.example.com"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "home_assistant.get_registries", Credentials: creds,
		Input: map[string]any{"include": []any{"entities", "areas"}},
	})
	if err != nil {
		t.Fatalf("get_registries: %v", err)
	}
	registries := out.(map[string]any)
	if registries["entities"] == nil || registries["areas"] == nil || registries["devices"] != nil {
		t.Fatalf("registries = %#v", registries)
	}
	if len(commands) != 2 || commands[0]["type"] != "config/entity_registry/list" || commands[1]["type"] != "config/area_registry/list" {
		t.Fatalf("commands = %#v", commands)
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"search_related", map[string]any{"itemType": "entity_id", "itemId": "light.kitchen"}},
		{"list_device_automations", map[string]any{"deviceId": "dev-1"}},
		{"execute_script", map[string]any{"sequence": []any{map[string]any{"service": "light.turn_on"}}}},
		{"validate_config", map[string]any{"triggers": []any{map[string]any{"platform": "state"}}}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "home_assistant." + tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"get_registries", map[string]any{"include": []any{"unknown"}}},
		{"execute_script", map[string]any{}},
		{"validate_config", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "home_assistant." + tc.action, Credentials: creds, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	badCreds := `{"apiKey":"wrong-token","baseUrl":"https://ha.example.com"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "home_assistant.validate_config", Credentials: badCreds,
		Input: map[string]any{"actions": []any{map[string]any{"service": "light.turn_on"}}},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "wrong-token") {
		t.Fatalf("token leaked: %v", err)
	}
}

func readClientFrame(reader *bufio.Reader) (map[string]any, error) {
	header := make([]byte, 2)
	if _, err := reader.Read(header); err != nil {
		return nil, err
	}
	length := uint64(header[1] & 0x7f)
	if length == 126 {
		var extra [2]byte
		if _, err := reader.Read(extra[:]); err != nil {
			return nil, err
		}
		length = uint64(binary.BigEndian.Uint16(extra[:]))
	} else if length == 127 {
		var extra [8]byte
		if _, err := reader.Read(extra[:]); err != nil {
			return nil, err
		}
		length = binary.BigEndian.Uint64(extra[:])
	}
	var mask [4]byte
	if _, err := reader.Read(mask[:]); err != nil {
		return nil, err
	}
	payload := make([]byte, length)
	if _, err := reader.Read(payload); err != nil {
		return nil, err
	}
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	var value map[string]any
	err := json.Unmarshal(payload, &value)
	return value, err
}
