package productivity

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const homeAssistantRequestTimeout = 30 * time.Second

type homeAssistantExecutor struct {
	client  *http.Client
	baseURL string // optional test override
}

func NewHomeAssistantExecutor() *homeAssistantExecutor {
	return &homeAssistantExecutor{client: http.DefaultClient}
}

func (e *homeAssistantExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, baseURL, err := homeAssistantCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}
	redact := func(err error) error { return providers.ProviderRedactError(err, apiKey) }
	action := strings.TrimPrefix(req.ActionID, "home_assistant.")

	if homeAssistantWSActions[action] {
		return e.wsAction(ctx, action, req.Input, baseURL, apiKey, redact)
	}
	return e.restAction(ctx, action, req.Input, baseURL, apiKey, redact)
}

var homeAssistantWSActions = map[string]bool{
	"get_registries": true, "search_related": true, "list_device_automations": true,
	"execute_script": true, "validate_config": true,
}

func homeAssistantCredential(credentials string) (string, string, error) {
	var raw struct {
		APIKey string            `json:"apiKey"`
		Base   string            `json:"baseUrl"`
		Values map[string]string `json:"values"`
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil || strings.TrimSpace(raw.APIKey) == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Home Assistant Connection credential needs an apiKey.")
	}
	base := raw.Base
	if base == "" {
		base = raw.Values["baseUrl"]
	}
	if strings.TrimSpace(base) == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Home Assistant Connection credential needs a baseUrl.")
	}
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Home Assistant Connection baseUrl must be a clean HTTP(S) instance root URL.")
	}
	if !providers.AllowPrivateNetwork() {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Home Assistant Connection baseUrl host is not allowed.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	if path == "/api" {
		path = ""
	}
	parsed.Path, parsed.RawPath = path, ""
	return strings.TrimSpace(raw.APIKey), strings.TrimRight(parsed.String(), "/"), nil
}

func (e *homeAssistantExecutor) restAction(ctx context.Context, action string, input map[string]any, baseURL, apiKey string, redact func(error) error) (any, error) {
	method := http.MethodGet
	path, query, body := "", url.Values{}, any(nil)

	switch action {
	case "get_config":
		path = "/api/config"
	case "list_states":
		path = "/api/states"
	case "get_state":
		id, err := providers.ProviderInputString(input, "entityId")
		if err != nil {
			return nil, err
		}
		path = "/api/states/" + providers.JSEncode(id)
	case "list_services":
		path = "/api/services"
	case "call_service":
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		service, err := providers.ProviderInputString(input, "service")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/services/"+providers.JSEncode(domain)+"/"+providers.JSEncode(service)
		body = homeAssistantObject(input, "serviceData")
		if value, ok, err := providers.OptionalBool(input, "returnResponse"); err != nil {
			return nil, err
		} else if ok && value {
			query.Set("return_response", "true")
		}
	case "list_events":
		path = "/api/events"
	case "fire_event":
		eventType, err := providers.ProviderInputString(input, "eventType")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/events/"+providers.JSEncode(eventType)
		body = homeAssistantObject(input, "eventData")
	case "render_template":
		template, err := providers.ProviderInputString(input, "template")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/template"
		payload := map[string]any{"template": template}
		if value, ok := input["variables"].(map[string]any); ok {
			payload["variables"] = value
		}
		body = payload
	case "get_history":
		entityIDs, ok, err := providers.OptionalStringSlice(input, "entityIds")
		if err != nil || !ok || len(entityIDs) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "entityIds is required.")
		}
		cleaned := make([]string, 0, len(entityIDs))
		for _, id := range entityIDs {
			if text := strings.TrimSpace(id); text != "" {
				cleaned = append(cleaned, text)
			}
		}
		if len(cleaned) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "entityIds must contain at least one entity id.")
		}
		startTime := providers.ProviderOptionalString(input, "startTime")
		path = "/api/history/period"
		if startTime != "" {
			path += "/" + providers.JSEncode(startTime)
		}
		query.Set("filter_entity_id", strings.Join(cleaned, ","))
		providers.SetQueryString(query, "end_time", providers.ProviderOptionalString(input, "endTime"))
		for _, key := range []string{"minimalResponse", "noAttributes", "skipInitialState"} {
			if value, ok, err := providers.OptionalBool(input, key); err != nil {
				return nil, err
			} else if ok && value {
				target := map[string]string{"minimalResponse": "minimal_response", "noAttributes": "no_attributes", "skipInitialState": "skip_initial_state"}[key]
				query.Set(target, "1")
			}
		}
		if value, ok, err := providers.OptionalBool(input, "significantChangesOnly"); err != nil {
			return nil, err
		} else if ok {
			query.Set("significant_changes_only", strconv.FormatBool(value))
		}
	case "get_logbook":
		startTime := providers.ProviderOptionalString(input, "startTime")
		path = "/api/logbook"
		if startTime != "" {
			path += "/" + providers.JSEncode(startTime)
		}
		if ids, ok, err := providers.OptionalStringSlice(input, "entityIds"); err != nil {
			return nil, err
		} else if ok && len(ids) > 0 {
			query.Set("entity", strings.Join(ids, ","))
		}
		providers.SetQueryString(query, "end_time", providers.ProviderOptionalString(input, "endTime"))
		if period, ok, err := providers.ProviderOptionalInt(input, "period"); err != nil {
			return nil, err
		} else if ok {
			query.Set("period", strconv.Itoa(period))
		}
		providers.SetQueryString(query, "context_id", providers.ProviderOptionalString(input, "contextId"))
	case "list_calendars":
		path = "/api/calendars"
	case "list_calendar_events":
		id, err := providers.ProviderInputString(input, "entityId")
		if err != nil {
			return nil, err
		}
		start, err := providers.ProviderInputString(input, "start")
		if err != nil {
			return nil, err
		}
		end, err := providers.ProviderInputString(input, "end")
		if err != nil {
			return nil, err
		}
		path = "/api/calendars/" + providers.JSEncode(id)
		query.Set("start", start)
		query.Set("end", end)
	case "get_error_log":
		payload, err := e.request(ctx, baseURL, apiKey, http.MethodGet, "/api/error_log", nil, nil)
		if err != nil {
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && runtimeError.Status == http.StatusNotFound {
				// The endpoint only exists when Home Assistant runs with file logging.
				return nil, redact(&contract.RuntimeError{
					Code: "provider_error", Status: http.StatusNotFound,
					Message: "This Home Assistant instance does not expose an error log. The endpoint exists only when Home Assistant is started with file logging enabled.",
				})
			}
			return nil, err
		}
		return map[string]any{"log": string(payload)}, nil
	case "check_config":
		method, path = http.MethodPost, "/api/config/core/check_config"
	default:
		domain := homeAssistantConfigActionDomains[action]
		if domain.component == "" {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", reqActionID(action))
		}
		key := providers.ProviderOptionalString(input, domain.keyField)
		if key == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", domain.keyField)
		}
		if domain.slug && !homeAssistantScriptSlug.MatchString(key) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a slug of lowercase letters, digits, and underscores.", domain.keyField)
		}
		path = "/api/config/" + domain.component + "/config/" + providers.JSEncode(key)
		if strings.HasPrefix(action, "save_") {
			method = http.MethodPost
			config, err := providers.RequiredObject(input, "config")
			if err != nil {
				return nil, err
			}
			body = config
		} else if strings.HasPrefix(action, "delete_") {
			method = http.MethodDelete
		}
	}

	raw, err := e.request(ctx, baseURL, apiKey, method, path, query, body)
	if err != nil {
		return nil, err
	}
	if action == "render_template" {
		return map[string]any{"result": string(raw)}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, redact(err)
	}

	switch action {
	case "get_config":
		return map[string]any{"config": payload}, nil
	case "list_states":
		return map[string]any{"states": payload}, nil
	case "get_state":
		return map[string]any{"state": payload}, nil
	case "list_services":
		return map[string]any{"services": payload}, nil
	case "call_service":
		if items, ok := payload.([]any); ok {
			return map[string]any{"changedStates": items, "serviceResponse": nil}, nil
		}
		object, _ := payload.(map[string]any)
		changed := []any{}
		if object != nil {
			if items, ok := object["changed_states"].([]any); ok {
				changed = items
			}
		}
		var serviceResponse any
		if object != nil {
			if nested, ok := object["service_response"].(map[string]any); ok {
				serviceResponse = nested
			} else {
				serviceResponse = object
			}
		}
		return map[string]any{"changedStates": changed, "serviceResponse": serviceResponse}, nil
	case "list_events":
		return map[string]any{"events": payload}, nil
	case "fire_event":
		return map[string]any{"response": payload}, nil
	case "render_template":
		return map[string]any{"result": string(raw)}, nil
	case "get_history":
		return map[string]any{"history": payload}, nil
	case "get_logbook":
		return map[string]any{"entries": payload}, nil
	case "list_calendars":
		return map[string]any{"calendars": payload}, nil
	case "list_calendar_events":
		return map[string]any{"events": payload}, nil
	case "check_config":
		object, _ := payload.(map[string]any)
		result := "unknown"
		if object != nil {
			if text, ok := object["result"].(string); ok {
				result = text
			}
		}
		return map[string]any{"result": result, "errors": object["errors"], "warnings": object["warnings"]}, nil
	default:
		if strings.HasPrefix(action, "get_") {
			return map[string]any{"config": payload}, nil
		}
		result := "ok"
		if object, ok := payload.(map[string]any); ok {
			if text, ok := object["result"].(string); ok {
				result = text
			}
		}
		return map[string]any{"result": result}, nil
	}
}

func reqActionID(action string) string { return "home_assistant." + action }

func homeAssistantObject(input map[string]any, field string) map[string]any {
	object, _ := input[field].(map[string]any)
	if object == nil {
		return map[string]any{}
	}
	return object
}

var homeAssistantScriptSlug = regexp.MustCompile(`^[a-z0-9_]+$`)

type homeAssistantConfigDomainSpec struct {
	component, keyField string
	slug                bool
}

var homeAssistantConfigActionDomains = map[string]homeAssistantConfigDomainSpec{
	"get_automation_config":    {"automation", "automationId", false},
	"save_automation_config":   {"automation", "automationId", false},
	"delete_automation_config": {"automation", "automationId", false},
	"get_script_config":        {"script", "scriptKey", true},
	"save_script_config":       {"script", "scriptKey", true},
	"delete_script_config":     {"script", "scriptKey", true},
	"get_scene_config":         {"scene", "sceneId", false},
	"save_scene_config":        {"scene", "sceneId", false},
	"delete_scene_config":      {"scene", "sceneId", false},
}

func (e *homeAssistantExecutor) request(ctx context.Context, baseURL, apiKey, method, path string, query url.Values, body any) ([]byte, error) {
	target := baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{
		"Authorization": "Bearer " + apiKey,
		"Content-Type":  "application/json",
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.APIKeyErrorMessage(raw, status)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}

	return raw, nil
}

func (e *homeAssistantExecutor) wsAction(ctx context.Context, action string, input map[string]any, baseURL, apiKey string, redact func(error) error) (any, error) {
	commands, err := homeAssistantWSCommands(action, input)
	if err != nil {
		return nil, err
	}
	wsURL, err := url.Parse(baseURL)
	if err != nil {
		return nil, redact(err)
	}
	if wsURL.Scheme == "https" {
		wsURL.Scheme = "wss"
	} else {
		wsURL.Scheme = "ws"
	}
	wsURL.Path = strings.TrimRight(wsURL.Path, "/") + "/api/websocket"

	socket, err := homeAssistantWSDial(ctx, e.client, wsURL.String())
	if err != nil {
		return nil, redact(err)
	}
	defer socket.Close()

	results, err := homeAssistantWSRun(ctx, socket, apiKey, commands)
	if err != nil {
		return nil, redact(err)
	}

	switch action {
	case "get_registries":
		out := map[string]any{"entities": nil, "devices": nil, "areas": nil, "floors": nil, "labels": nil}
		for i, name := range homeAssistantRegistryOrder(input) {
			if i < len(results) {
				out[name] = results[i]
			}
		}
		return out, nil
	case "search_related":
		object, _ := results[0].(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		return map[string]any{"related": object}, nil
	case "list_device_automations":
		triggers, conditions, actions := []any{}, []any{}, []any{}
		if len(results) > 0 {
			if items, ok := results[0].([]any); ok {
				triggers = items
			}
		}
		if len(results) > 1 {
			if items, ok := results[1].([]any); ok {
				conditions = items
			}
		}
		if len(results) > 2 {
			if items, ok := results[2].([]any); ok {
				actions = items
			}
		}
		return map[string]any{"triggers": triggers, "conditions": conditions, "actions": actions}, nil
	case "execute_script":
		object, _ := results[0].(map[string]any)
		var contextValue, responseValue any
		if object != nil {
			contextValue, responseValue = object["context"], object["response"]
		}
		return map[string]any{"context": contextValue, "response": responseValue}, nil
	default:
		object, _ := results[0].(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		return map[string]any{"validation": object}, nil
	}
}

var homeAssistantRegistryNames = []string{"entities", "devices", "areas", "floors", "labels"}

func homeAssistantRegistryOrder(input map[string]any) []string {
	value, exists := input["include"]
	if !exists || value == nil {
		return homeAssistantRegistryNames
	}
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return homeAssistantRegistryNames
	}
	out := []string{}
	for _, item := range items {
		text, _ := item.(string)
		for _, name := range homeAssistantRegistryNames {
			if text == name {
				found := false
				for _, existing := range out {
					if existing == name {
						found = true
					}
				}
				if !found {
					out = append(out, name)
				}
			}
		}
	}
	if len(out) != len(items) {
		return nil // invalid registry name is rejected by homeAssistantWSCommands
	}
	return out
}

var homeAssistantRegistryCommands = map[string]string{
	"entities": "config/entity_registry/list",
	"devices":  "config/device_registry/list",
	"areas":    "config/area_registry/list",
	"floors":   "config/floor_registry/list",
	"labels":   "config/label_registry/list",
}

func homeAssistantWSCommands(action string, input map[string]any) ([]map[string]any, error) {
	switch action {
	case "get_registries":
		if input["include"] != nil {
			if _, ok := input["include"].([]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "include must be an array of registry names.")
			}
		}
		names := homeAssistantRegistryOrder(input)
		if names == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "include must only contain entities, devices, areas, floors, labels.")
		}
		commands := make([]map[string]any, 0, len(names))
		for _, name := range names {
			commands = append(commands, map[string]any{"type": homeAssistantRegistryCommands[name]})
		}
		return commands, nil
	case "search_related":
		itemType, err := providers.ProviderInputString(input, "itemType")
		if err != nil {
			return nil, err
		}
		itemID, err := providers.ProviderInputString(input, "itemId")
		if err != nil {
			return nil, err
		}
		return []map[string]any{{"type": "search/related", "item_type": itemType, "item_id": itemID}}, nil
	case "list_device_automations":
		deviceID, err := providers.ProviderInputString(input, "deviceId")
		if err != nil {
			return nil, err
		}
		return []map[string]any{
			{"type": "device_automation/trigger/list", "device_id": deviceID},
			{"type": "device_automation/condition/list", "device_id": deviceID},
			{"type": "device_automation/action/list", "device_id": deviceID},
		}, nil
	case "execute_script":
		sequence, ok := input["sequence"].([]any)
		if !ok || len(sequence) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sequence must be a non-empty array.")
		}
		command := map[string]any{"type": "execute_script", "sequence": sequence}
		if variables, ok := input["variables"].(map[string]any); ok {
			command["variables"] = variables
		}
		return []map[string]any{command}, nil
	case "validate_config":
		command := map[string]any{"type": "validate_config"}
		hasAny := false
		for _, key := range []string{"triggers", "conditions", "actions"} {
			if value, ok := input[key].([]any); ok {
				command[key] = value
				hasAny = true
			}
		}
		if !hasAny {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of triggers, conditions, or actions is required.")
		}
		return []map[string]any{command}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action home_assistant.%s is not supported.", action)
	}
}

// Minimal RFC 6455 text-frame WebSocket client for Home Assistant's in-band
// authentication command protocol.
type homeAssistantSocket struct {
	conn   io.ReadWriteCloser
	reader *bufio.Reader
}

func homeAssistantWSDial(ctx context.Context, client *http.Client, wsURL string) (*homeAssistantSocket, error) {
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, homeAssistantRequestTimeout)
	defer cancel()

	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	requestURL := strings.Replace(wsURL, "wss://", "https://", 1)
	requestURL = strings.Replace(requestURL, "ws://", "http://", 1)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Home Assistant WebSocket URL is invalid.")
	}
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Key", base64.StdEncoding.EncodeToString(nonce))
	req.Header.Set("Sec-WebSocket-Version", "13")

	response, err := client.Do(req)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Home Assistant WebSocket connection failed: %s.", err)
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		response.Body.Close()
		return nil, providers.ProviderStatusError(response.StatusCode, "Home Assistant WebSocket upgrade failed")
	}
	upgrader, ok := response.Body.(io.ReadWriteCloser)
	if !ok {
		response.Body.Close()
		return nil, contract.Errorf(contract.ErrProviderRequest, "Home Assistant WebSocket upgrade returned no bidirectional stream.")
	}

	return &homeAssistantSocket{conn: upgrader, reader: bufio.NewReader(upgrader)}, nil
}

func (s *homeAssistantSocket) Close() error { return s.conn.Close() }

func (s *homeAssistantSocket) readMessage() (map[string]any, error) {
	for {
		header := make([]byte, 2)
		if _, err := io.ReadFull(s.reader, header); err != nil {
			return nil, err
		}
		opcode := header[0] & 0x0f
		masked := header[1]&0x80 != 0
		length := uint64(header[1] & 0x7f)
		switch length {
		case 126:
			var extended [2]byte
			if _, err := io.ReadFull(s.reader, extended[:]); err != nil {
				return nil, err
			}
			length = uint64(binary.BigEndian.Uint16(extended[:]))
		case 127:
			var extended [8]byte
			if _, err := io.ReadFull(s.reader, extended[:]); err != nil {
				return nil, err
			}
			length = binary.BigEndian.Uint64(extended[:])
		}
		if length > providers.ProviderMaxResponseBytes {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Home Assistant WebSocket message exceeded size limit.")
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(s.reader, mask[:]); err != nil {
				return nil, err
			}
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(s.reader, payload); err != nil {
			return nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= mask[i%4]
			}
		}
		switch opcode {
		case 0x9: // ping → pong
			if err := s.writeFrame(0xa, payload); err != nil {
				return nil, err
			}
			continue
		case 0xa: // pong
			continue
		case 0x8: // close
			return nil, io.EOF
		case 0x1, 0x2:
			var message map[string]any
			if err := json.Unmarshal(payload, &message); err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Home Assistant sent an unreadable WebSocket message.")
			}
			return message, nil
		default:
			continue
		}
	}
}

func (s *homeAssistantSocket) writeFrame(opcode byte, payload []byte) error {
	frame := []byte{0x80 | opcode}
	switch {
	case len(payload) < 126:
		frame = append(frame, 0x80|byte(len(payload)))
	case len(payload) <= 0xffff:
		frame = append(frame, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	default:
		frame = append(frame, 0x80|127)
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(payload)))
		frame = append(frame, length[:]...)
	}
	mask := make([]byte, 4)
	if _, err := rand.Read(mask); err != nil {
		return err
	}
	frame = append(frame, mask[:]...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	_, err := s.conn.Write(frame)
	return err
}

func (s *homeAssistantSocket) sendJSON(value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.writeFrame(0x1, raw)
}

func homeAssistantWSRun(ctx context.Context, socket *homeAssistantSocket, apiKey string, commands []map[string]any) ([]any, error) {
	deadline := time.Now().Add(homeAssistantRequestTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	next := func() (map[string]any, error) {
		if time.Now().After(deadline) {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusGatewayTimeout, Message: "Home Assistant WebSocket request timed out."}
		}
		return socket.readMessage()
	}

	greeting, err := next()
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Home Assistant WebSocket handshake failed: %s.", err)
	}
	if greeting["type"] != "auth_ok" {
		if greeting["type"] != "auth_required" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Home Assistant sent an unexpected WebSocket handshake message.")
		}
		if err := socket.sendJSON(map[string]any{"type": "auth", "access_token": apiKey}); err != nil {
			return nil, err
		}
		auth, err := next()
		if err != nil {
			return nil, err
		}
		if auth["type"] != "auth_ok" {
			if auth["type"] == "auth_invalid" {
				return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusUnauthorized, fmt.Sprintf("Home Assistant rejected the access token: %v", auth["message"])), apiKey)
			}
			return nil, contract.Errorf(contract.ErrProviderRequest, "Home Assistant sent an unexpected WebSocket authentication response.")
		}
	}

	results := make([]any, len(commands))
	pending := make(map[int]int, len(commands))
	for i, command := range commands {
		id := i + 1
		pending[id] = i
		command["id"] = id
		if err := socket.sendJSON(command); err != nil {
			return nil, err
		}
	}
	for len(pending) > 0 {
		message, err := next()
		if err != nil {
			return nil, err
		}
		if message["type"] != "result" {
			continue
		}
		id, ok := providers.ProviderInteger(message["id"])
		if !ok {
			continue
		}
		index, exists := pending[id]
		if !exists {
			continue
		}
		delete(pending, id)
		if message["success"] != true {
			return nil, homeAssistantWSCommandError(message["error"], commands[index]["type"])
		}
		results[index] = message["result"]
	}

	return results, nil
}

func homeAssistantWSCommandError(value any, commandType any) error {
	object, _ := value.(map[string]any)
	message, _ := object["message"].(string)
	if message == "" {
		message = fmt.Sprintf("Home Assistant rejected the %v command", commandType)
	}
	code, _ := object["code"].(string)
	switch code {
	case "unauthorized":
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusForbidden, Message: message}
	case "not_found", "unknown_command":
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusNotFound, Message: message}
	case "invalid_format", "id_reuse":
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}
