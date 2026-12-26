package comms

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	pushoverAPIBaseURL     = "https://api.pushover.net"
	pushoverIconBaseURL    = "https://api.pushover.net/icons"
	pushoverWebsocketURL   = "wss://client.pushover.net/push"
	pushoverMaxAttachBytes = 5 << 20
)

type pushoverExecutor struct {
	client       *http.Client
	baseURL      string
	iconBaseURL  string
	websocketURL string
}

func NewPushoverExecutor() *pushoverExecutor {
	return &pushoverExecutor{
		client:       http.DefaultClient,
		baseURL:      pushoverAPIBaseURL + "/1",
		iconBaseURL:  pushoverIconBaseURL,
		websocketURL: pushoverWebsocketURL,
	}
}

var pushoverActionNames = map[string]bool{
	"pushover.send_message":                    true,
	"pushover.validate_user_or_group":          true,
	"pushover.get_app_limits":                  true,
	"pushover.get_app_token":                   true,
	"pushover.get_team_api_token":              true,
	"pushover.store_team_api_token":            true,
	"pushover.get_app_icon_image":              true,
	"pushover.get_receipt_status":              true,
	"pushover.cancel_receipt_retries":          true,
	"pushover.cancel_retries_by_tag":           true,
	"pushover.update_glances":                  true,
	"pushover.create_group":                    true,
	"pushover.list_groups":                     true,
	"pushover.get_group":                       true,
	"pushover.add_group_user":                  true,
	"pushover.remove_group_user":               true,
	"pushover.disable_group_user":              true,
	"pushover.enable_group_user":               true,
	"pushover.rename_group":                    true,
	"pushover.assign_license":                  true,
	"pushover.check_license_credits":           true,
	"pushover.subscription_flow":               true,
	"pushover.add_team_user":                   true,
	"pushover.remove_team_user":                true,
	"pushover.client_login":                    true,
	"pushover.register_client_device":          true,
	"pushover.fetch_client_messages":           true,
	"pushover.ack_delete_messages_up_to_id":    true,
	"pushover.listen_client_websocket":         true,
}

type pushoverCredential struct {
	APIKey    string `json:"apiKey"`
	TeamToken string `json:"teamToken"`
}

func (e *pushoverExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !pushoverActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := pushoverParseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	secrets := []string{credential.APIKey, credential.TeamToken}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	appToken := credential.APIKey
	if override := strings.TrimSpace(providers.ProviderOptionalString(input, "token")); override != "" {
		appToken = override
		secrets = append(secrets, override)
	}
	for _, key := range []string{"secret", "password", "twofa"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			secrets = append(secrets, value)
		}
	}

	switch req.ActionID {
	case "pushover.get_app_token":
		return map[string]any{"token": appToken}, nil
	case "pushover.get_team_api_token":
		teamToken := credential.TeamToken
		if override := strings.TrimSpace(providers.ProviderOptionalString(input, "token")); override != "" {
			teamToken = override
		}
		if teamToken == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "team token is required; provide input.token or configure Team API Token.")
		}
		return map[string]any{"token": teamToken}, nil
	case "pushover.subscription_flow":
		code, err := providers.ProviderInputString(input, "subscription_code")
		if err != nil {
			return nil, err
		}
		return map[string]any{"subscription_code": code}, nil
	case "pushover.get_app_icon_image":
		return e.getIcon(ctx, input, secrets)
	case "pushover.listen_client_websocket":
		return e.listenWebsocket(ctx, input, secrets)
	}

	query := url.Values{}
	form := url.Values{}
	var multipart *providers.MultipartBody
	method := http.MethodGet
	path := ""
	switch req.ActionID {
	case "pushover.send_message":
		user, err := providers.ProviderInputString(input, "user")
		if err != nil {
			return nil, err
		}
		message, err := providers.ProviderInputString(input, "message")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/messages.json"
		form.Set("token", appToken)
		form.Set("user", user)
		form.Set("message", message)
		pushoverSetForm(input, form, map[string]string{
			"device": "device", "title": "title", "url": "url", "url_title": "url_title",
			"priority": "priority", "ttl": "ttl", "retry": "retry", "expire": "expire",
			"timestamp": "timestamp", "callback": "callback", "sound": "sound", "tags": "tags",
		})
		if html, ok, err := providers.ProviderOptionalBool(input, "html"); err != nil {
			return nil, err
		} else if ok && html {
			form.Set("html", "1")
		}
		if mono, ok, err := providers.ProviderOptionalBool(input, "monospace"); err != nil {
			return nil, err
		} else if ok && mono {
			form.Set("monospace", "1")
		}
		attachment, err := pushoverAttachment(input)
		if err != nil {
			return nil, err
		}
		if attachment != nil {
			parts := make([]providers.MultipartPart, 0, len(form)+1)
			for key, values := range form {
				for _, value := range values {
					parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(value)})
				}
			}
			parts = append(parts, *attachment)
			multipart = &providers.MultipartBody{Parts: parts}
		}
	case "pushover.validate_user_or_group":
		user, err := providers.ProviderInputString(input, "user")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/users/validate.json"
		form.Set("token", appToken)
		form.Set("user", user)
		pushoverSetForm(input, form, map[string]string{"device": "device"})
	case "pushover.get_app_limits":
		path = "/apps/limits.json"
		query.Set("token", appToken)
	case "pushover.store_team_api_token":
		token, err := providers.ProviderInputString(input, "token")
		if err != nil {
			return nil, err
		}
		secrets = append(secrets, token)
		path = "/teams.json"
		query.Set("token", token)
	case "pushover.get_receipt_status":
		receipt, err := providers.ProviderInputString(input, "receipt")
		if err != nil {
			return nil, err
		}
		path = "/receipts/" + providers.JSEncode(receipt) + ".json"
		query.Set("token", appToken)
	case "pushover.cancel_receipt_retries":
		receipt, err := providers.ProviderInputString(input, "receipt")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/receipts/"+providers.JSEncode(receipt)+"/cancel.json"
		form.Set("token", appToken)
	case "pushover.cancel_retries_by_tag":
		tag, err := providers.ProviderInputString(input, "tag")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/receipts/cancel_by_tag/"+providers.JSEncode(tag)+".json"
		form.Set("token", appToken)
	case "pushover.update_glances":
		user, err := providers.ProviderInputString(input, "user")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/glances.json"
		form.Set("token", appToken)
		form.Set("user", user)
		pushoverSetForm(input, form, map[string]string{
			"device": "device", "title": "title", "text": "text", "subtext": "subtext",
			"count": "count", "percent": "percent",
		})
	case "pushover.create_group":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/groups.json"
		form.Set("token", appToken)
		form.Set("name", name)
	case "pushover.list_groups":
		path = "/groups.json"
		query.Set("token", appToken)
	case "pushover.get_group":
		key, err := providers.ProviderInputString(input, "group_key")
		if err != nil {
			return nil, err
		}
		path = "/groups/" + providers.JSEncode(key) + ".json"
		query.Set("token", appToken)
	case "pushover.add_group_user", "pushover.remove_group_user", "pushover.disable_group_user", "pushover.enable_group_user", "pushover.rename_group":
		key, err := providers.ProviderInputString(input, "group_key")
		if err != nil {
			return nil, err
		}
		suffix := map[string]string{
			"pushover.add_group_user":      "add_user.json",
			"pushover.remove_group_user":   "remove_user.json",
			"pushover.disable_group_user":  "disable_user.json",
			"pushover.enable_group_user":   "enable_user.json",
			"pushover.rename_group":        "rename.json",
		}[req.ActionID]
		method, path = http.MethodPost, "/groups/"+providers.JSEncode(key)+"/"+suffix
		form.Set("token", appToken)
		if req.ActionID == "pushover.rename_group" {
			name, err := providers.ProviderInputString(input, "name")
			if err != nil {
				return nil, err
			}
			form.Set("name", name)
		} else {
			user, err := providers.ProviderInputString(input, "user")
			if err != nil {
				return nil, err
			}
			form.Set("user", user)
			pushoverSetForm(input, form, map[string]string{"device": "device", "memo": "memo"})
		}
	case "pushover.assign_license":
		user := providers.ProviderOptionalString(input, "user")
		email := providers.ProviderOptionalString(input, "email")
		if user == "" && email == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "user or email is required.")
		}
		method, path = http.MethodPost, "/licenses/assign.json"
		form.Set("token", appToken)
		pushoverSetForm(input, form, map[string]string{"user": "user", "email": "email", "os": "os"})
	case "pushover.check_license_credits":
		path = "/licenses.json"
		query.Set("token", appToken)
	case "pushover.add_team_user":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/teams/add_user.json"
		form.Set("token", pushoverTeamToken(credential, appToken))
		form.Set("email", email)
		pushoverSetForm(input, form, map[string]string{"name": "name", "password": "password", "group": "group"})
		for _, key := range []string{"instant", "admin"} {
			if enabled, ok, err := providers.ProviderOptionalBool(input, key); err != nil {
				return nil, err
			} else if ok && enabled {
				form.Set(key, "true")
			}
		}
	case "pushover.remove_team_user":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/teams/remove_user.json"
		form.Set("token", pushoverTeamToken(credential, appToken))
		form.Set("email", email)
	case "pushover.client_login":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		password, err := providers.ProviderInputString(input, "password")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/users/login.json"
		form.Set("email", email)
		form.Set("password", password)
		pushoverSetForm(input, form, map[string]string{"twofa": "twofa"})
	case "pushover.register_client_device":
		secret, err := providers.ProviderInputString(input, "secret")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/devices.json"
		form.Set("secret", secret)
		form.Set("name", name)
		form.Set("os", "O")
		if osName := providers.ProviderOptionalString(input, "os"); osName != "" {
			form.Set("os", osName)
		}
	case "pushover.fetch_client_messages":
		secret, err := providers.ProviderInputString(input, "secret")
		if err != nil {
			return nil, err
		}
		deviceID, err := providers.ProviderInputString(input, "device_id")
		if err != nil {
			return nil, err
		}
		path = "/messages.json"
		query.Set("secret", secret)
		query.Set("device_id", deviceID)
	case "pushover.ack_delete_messages_up_to_id":
		secret, err := providers.ProviderInputString(input, "secret")
		if err != nil {
			return nil, err
		}
		deviceID, err := providers.ProviderInputString(input, "device_id")
		if err != nil {
			return nil, err
		}
		message, err := providers.ProviderInputString(input, "message")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/devices/"+providers.JSEncode(deviceID)+"/update_highest_message.json"
		form.Set("secret", secret)
		form.Set("message", message)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"user-agent": providers.ProviderUserAgent}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	switch {
	case multipart != nil:
		call.Multipart = multipart
	case method == http.MethodPost:
		call.Form = form
		headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
	}
	return e.call(ctx, call, secrets)
}

func (e *pushoverExecutor) call(ctx context.Context, call providers.ProviderCall, secrets []string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := pushoverErrorMessage(payload)
		if message == "" {
			message = providers.ProviderExtractErrorMessage(raw)
		}
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), secrets...)
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secrets...))
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(parseErr, secrets...)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pushover returned a non-JSON object response.")
	}
	if code, ok := pushoverNumber(record["status"]); !ok || code != 1 {
		message := pushoverErrorMessage(record)
		if message == "" {
			message = "pushover request failed"
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secrets...))
	}
	return record, nil
}

func (e *pushoverExecutor) getIcon(ctx context.Context, input map[string]any, secrets []string) (any, error) {
	icon, err := providers.ProviderInputString(input, "icon")
	if err != nil {
		return nil, err
	}
	target := strings.TrimRight(e.iconBaseURL, "/") + "/" + providers.JSEncode(icon) + ".png"
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		if status == http.StatusNotFound {
			return nil, contract.Errorf(contract.ErrInvalidInput, "unknown pushover icon: %s", icon)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, ""), secrets...)
	}
	return map[string]any{
		"icon":       icon,
		"url":        target,
		"mimeType":   "image/png",
		"dataBase64": base64.StdEncoding.EncodeToString(raw),
	}, nil
}

func (e *pushoverExecutor) listenWebsocket(ctx context.Context, input map[string]any, secrets []string) (any, error) {
	secret, err := providers.ProviderInputString(input, "secret")
	if err != nil {
		return nil, err
	}
	deviceID, err := providers.ProviderInputString(input, "device_id")
	if err != nil {
		return nil, err
	}
	timeout := 60 * time.Second
	if seconds, ok, err := providers.ProviderOptionalInt(input, "timeout"); err != nil {
		return nil, err
	} else if ok {
		if seconds < 1 {
			seconds = 1
		}
		if seconds > 300 {
			seconds = 300
		}
		timeout = time.Duration(seconds) * time.Second
	}
	events, err := pushoverReadWebsocket(ctx, e.websocketURL, "login:"+deviceID+":"+secret+"\n", timeout)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	return map[string]any{"events": events}, nil
}

func pushoverReadWebsocket(ctx context.Context, rawURL, login string, timeout time.Duration) ([]map[string]any, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "ws" && parsed.Scheme != "wss") {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime address is invalid.")
	}
	host := parsed.Hostname()
	if parsed.Port() == "" {
		if parsed.Scheme == "wss" {
			parsed.Host += ":443"
		} else {
			parsed.Host += ":80"
		}
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", parsed.Host)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime websocket connection failed.")
	}
	defer conn.Close()
	if parsed.Scheme == "wss" {
		tlsConn := tlsClient(conn, host)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime websocket connection failed.")
		}
		conn = tlsConn
	}
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(time.Now().Add(timeout)) {
		timeout = time.Until(deadline)
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime websocket connection failed.")
	}
	key := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime websocket connection failed.")
	}
	keyHeader := base64.StdEncoding.EncodeToString(key)
	sum := sha1.Sum([]byte(keyHeader + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	wantAccept := base64.StdEncoding.EncodeToString(sum[:])
	path := parsed.RequestURI()
	if path == "" {
		path = "/"
	}
	handshake := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", path, parsed.Host, keyHeader)
	if _, err := io.WriteString(conn, handshake); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime websocket connection failed.")
	}
	reader := bufio.NewReader(conn)
	statusLine, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime websocket connection failed.")
	}
	accept := ""
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime websocket connection failed.")
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "sec-websocket-accept:") {
			accept = strings.TrimSpace(trimmed[len("sec-websocket-accept:"):])
		}
	}
	if accept != wantAccept {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime websocket connection failed.")
	}
	if err := pushoverWriteWebsocketFrame(conn, login); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "pushover realtime websocket connection failed.")
	}

	events := make([]map[string]any, 0)
	for {
		opcode, payload, err := pushoverReadWebsocketFrame(reader)
		if err != nil {
			return events, nil
		}
		if opcode == 8 || opcode == 9 || opcode == 10 {
			if opcode == 9 {
				_ = pushoverWriteWebsocketFrame(conn, "")
			}
			continue
		}
		if opcode != 1 {
			continue
		}
		for _, char := range string(payload) {
			if char == '\n' || char == '\r' {
				continue
			}
			code := string(char)
			events = append(events, map[string]any{
				"code":        code,
				"event":       pushoverRealtimeEventName(code),
				"description": pushoverRealtimeEventDescription(code),
			})
			if code == "A" || code == "E" || code == "R" {
				return events, nil
			}
		}
	}
}

func pushoverWriteWebsocketFrame(w io.Writer, text string) error {
	payload := []byte(text)
	header := []byte{0x81}
	switch {
	case len(payload) < 126:
		header = append(header, byte(0x80|len(payload)))
	case len(payload) <= 65535:
		header = append(header, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	default:
		header = append(header, 0x80|127, 0, 0, 0, 0, byte(len(payload)>>24), byte(len(payload)>>16), byte(len(payload)>>8), byte(len(payload)))
	}
	mask := make([]byte, 4)
	if _, err := io.ReadFull(rand.Reader, mask); err != nil {
		return err
	}
	header = append(header, mask...)
	masked := make([]byte, len(payload))
	for i, b := range payload {
		masked[i] = b ^ mask[i%4]
	}
	_, err := w.Write(append(header, masked...))
	return err
}

func pushoverReadWebsocketFrame(r *bufio.Reader) (byte, []byte, error) {
	header, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	lengthByte, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	masked := lengthByte&0x80 != 0
	length := int(lengthByte & 0x7f)
	switch length {
	case 126:
		var buf [2]byte
		if _, err := io.ReadFull(r, buf[:]); err != nil {
			return 0, nil, err
		}
		length = int(binary.BigEndian.Uint16(buf[:]))
	case 127:
		var buf [8]byte
		if _, err := io.ReadFull(r, buf[:]); err != nil {
			return 0, nil, err
		}
		length = int(binary.BigEndian.Uint64(buf[:]))
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	if length > pushoverMaxAttachBytes {
		return 0, nil, io.ErrUnexpectedEOF
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return header & 0x0f, payload, nil
}

func pushoverRealtimeEventName(code string) string {
	switch code {
	case "#":
		return "keepalive"
	case "!":
		return "new_message"
	case "R":
		return "reload"
	case "E":
		return "error_relogin_required"
	case "A":
		return "error_session_replaced"
	default:
		return "unknown"
	}
}

func pushoverRealtimeEventDescription(code string) string {
	switch code {
	case "#":
		return "Keep-alive frame with no follow-up action required."
	case "!":
		return "A new message is available and the client should sync messages."
	case "R":
		return "Reconnect requested by the server."
	case "E":
		return "Permanent error reported by the server. The user should login again or re-enable the device."
	case "A":
		return "The device logged in from another session and the current session was closed."
	default:
		return "Unknown WebSocket frame returned by the Pushover realtime server."
	}
}

func pushoverParseCredential(credentials string) (pushoverCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return pushoverCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Pushover Connection has no api_key credential.")
	}
	var credential pushoverCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return pushoverCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Pushover Connection credential must be JSON with an apiKey.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.TeamToken = strings.TrimSpace(credential.TeamToken)
	if credential.APIKey == "" {
		return pushoverCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Pushover Connection credential needs an apiKey.")
	}
	return credential, nil
}

func pushoverTeamToken(credential pushoverCredential, appToken string) string {
	if credential.TeamToken != "" {
		return credential.TeamToken
	}
	return appToken
}

func pushoverSetForm(input map[string]any, form url.Values, fields map[string]string) {
	for inputKey, formKey := range fields {
		value := input[inputKey]
		if value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				form.Set(formKey, typed)
			}
		case bool:
			form.Set(formKey, strconv.FormatBool(typed))
		case float64:
			form.Set(formKey, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			form.Set(formKey, strconv.Itoa(typed))
		}
	}
}

func pushoverAttachment(input map[string]any) (*providers.MultipartPart, error) {
	if input["attachment"] != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Pushover transit file attachments are unavailable in the Go runtime; use attachment_base64.")
	}
	encoded := providers.ProviderOptionalString(input, "attachment_base64")
	if encoded == "" {
		return nil, nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "attachment_base64 must be valid base64.")
	}
	if len(data) > pushoverMaxAttachBytes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "attachment_base64 exceeds the 5 MiB limit.")
	}
	mimeType := providers.ProviderOptionalString(input, "attachment_type")
	if mimeType == "" {
		mimeType = "image/png"
	}
	return &providers.MultipartPart{
		Name:        "attachment",
		FileName:    "attachment",
		ContentType: mimeType,
		Content:     data,
	}, nil
}

func pushoverErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	items, ok := record["errors"].([]any)
	if !ok {
		return ""
	}
	messages := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			messages = append(messages, strings.TrimSpace(text))
		}
	}
	return strings.Join(messages, "; ")
}

func pushoverNumber(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), typed == float64(int(typed))
	case int:
		return typed, true
	default:
		return 0, false
	}
}

func tlsClient(conn net.Conn, host string) *tls.Conn {
	return tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
}
