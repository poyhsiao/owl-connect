package devtools

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const mqttRequestTimeout = 20 * time.Second

type mqttCredential struct {
	WebsocketURL             string `json:"websocketUrl"`
	Username                 string `json:"username"`
	ClientID                 string `json:"clientId"`
	Password                 string `json:"password"`
	ProtocolVersion          string `json:"protocolVersion"`
	AliyunInstanceID         string `json:"aliyunInstanceId"`
	AliyunDeviceAccessKeyID  string `json:"aliyunDeviceAccessKeyId"`
	AliyunDeviceAccessKeySec string `json:"aliyunDeviceAccessKeySecret"`
}

type mqttExecutor struct {
	allowPrivateNetwork bool
}

func NewMqttExecutor() *mqttExecutor {
	return &mqttExecutor{allowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *mqttExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "mqtt.publish_message" && req.ActionID != "mqtt.receive_messages" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var cred mqttCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The mqtt Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &cred); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The mqtt Connection credential must be a JSON object.")
	}
	cred.WebsocketURL = strings.TrimSpace(cred.WebsocketURL)
	cred.Username = strings.TrimSpace(cred.Username)
	cred.ClientID = strings.TrimSpace(cred.ClientID)
	cred.Password = strings.TrimSpace(cred.Password)
	cred.ProtocolVersion = strings.TrimSpace(cred.ProtocolVersion)
	cred.AliyunInstanceID = strings.TrimSpace(cred.AliyunInstanceID)
	cred.AliyunDeviceAccessKeyID = strings.TrimSpace(cred.AliyunDeviceAccessKeyID)
	cred.AliyunDeviceAccessKeySec = strings.TrimSpace(cred.AliyunDeviceAccessKeySec)
	secrets := []string{cred.WebsocketURL, cred.Password, cred.AliyunDeviceAccessKeySec}
	if cred.WebsocketURL == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "mqtt needs websocketUrl.")
	}
	parsed, err := mqttParseWebsocketURL(cred.WebsocketURL)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	if cred.ProtocolVersion == "" {
		cred.ProtocolVersion = "3.1.1"
	}
	if cred.ProtocolVersion != "3.1.1" && cred.ProtocolVersion != "5.0" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "protocolVersion must be 3.1.1 or 5.0.")
	}
	if cred.Password != "" && cred.Username == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "username is required when password is configured.")
	}
	if (cred.AliyunDeviceAccessKeyID == "") != (cred.AliyunDeviceAccessKeySec == "") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "aliyunDeviceAccessKeyId and aliyunDeviceAccessKeySecret must be configured together.")
	}
	if cred.AliyunInstanceID == "" && (cred.AliyunDeviceAccessKeyID != "" || cred.AliyunDeviceAccessKeySec != "") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "aliyunInstanceId is required for Alibaba Cloud device credentials.")
	}
	if cred.AliyunInstanceID != "" {
		if cred.ClientID == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "clientId is required for Alibaba Cloud device credentials.")
		}
		if cred.Username != "" || cred.Password != "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "username and password cannot be combined with Alibaba Cloud device credentials.")
		}
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if cred.AliyunInstanceID != "" {
		runtimeID := providers.ProviderOptionalString(input, "aliyunDeviceAccessKeyId")
		runtimeSecret := providers.ProviderOptionalString(input, "aliyunDeviceAccessKeySecret")
		secrets = append(secrets, runtimeSecret)
		if (runtimeID == "") != (runtimeSecret == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "aliyunDeviceAccessKeyId and aliyunDeviceAccessKeySecret must be provided together.")
		}
		if cred.AliyunDeviceAccessKeyID != "" && runtimeID != "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "runtime device credentials cannot override saved device credentials.")
		}
		if runtimeID != "" {
			cred.AliyunDeviceAccessKeyID, cred.AliyunDeviceAccessKeySec = runtimeID, runtimeSecret
		}
		if cred.AliyunDeviceAccessKeyID == "" || cred.AliyunDeviceAccessKeySec == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "aliyunDeviceAccessKeyId and aliyunDeviceAccessKeySecret are required for this MQTT action.")
		}
		mac := hmac.New(sha1.New, []byte(cred.AliyunDeviceAccessKeySec))
		_, _ = mac.Write([]byte(cred.ClientID))
		cred.Username = "DeviceCredential|" + cred.AliyunDeviceAccessKeyID + "|" + cred.AliyunInstanceID
		cred.Password = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	} else if providers.ProviderOptionalString(input, "aliyunDeviceAccessKeyId") != "" ||
		providers.ProviderOptionalString(input, "aliyunDeviceAccessKeySecret") != "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "runtime Alibaba Cloud device credentials require aliyunInstanceId in the MQTT connection.")
	}

	var result any
	if req.ActionID == "mqtt.publish_message" {
		result, err = e.publish(ctx, parsed, cred, input, secrets)
	} else {
		result, err = e.receive(ctx, parsed, cred, input, secrets)
	}
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	return result, nil
}

func mqttParseWebsocketURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("websocketUrl must be a valid URL")
	}
	if parsed.Scheme != "ws" && parsed.Scheme != "wss" {
		return nil, fmt.Errorf("websocketUrl must use ws or wss")
	}
	if parsed.User != nil || parsed.Fragment != "" {
		return nil, fmt.Errorf("websocketUrl must not contain credentials or a fragment")
	}
	return parsed, nil
}

func (e *mqttExecutor) dial(ctx context.Context, parsed *url.URL, cred mqttCredential) (*mqttConn, error) {
	if !e.allowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "websocketUrl must not target a private address.")
		}
	}
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	dialer := &net.Dialer{Timeout: mqttRequestTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(parsed.Hostname(), port))
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT connection failed: %s.", err)
	}
	if parsed.Scheme == "wss" {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: parsed.Hostname(), MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT connection failed: %s.", err)
		}
		conn = tlsConn
	}
	key := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		_ = conn.Close()
		return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT connection failed.")
	}
	keyHeader := base64.StdEncoding.EncodeToString(key)
	sum := sha1.Sum([]byte(keyHeader + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	wantAccept := base64.StdEncoding.EncodeToString(sum[:])
	path := parsed.RequestURI()
	if path == "" {
		path = "/"
	}
	handshake := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Protocol: mqtt\r\n\r\n",
		path, parsed.Host, keyHeader)
	if _, err := io.WriteString(conn, handshake); err != nil {
		_ = conn.Close()
		return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT connection failed.")
	}
	reader := bufio.NewReader(conn)
	statusLine, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		_ = conn.Close()
		return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT WebSocket handshake failed.")
	}
	accept, protocol := "", ""
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT WebSocket handshake failed.")
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			break
		}
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "sec-websocket-accept:") {
			accept = strings.TrimSpace(trimmed[len("sec-websocket-accept:"):])
		}
		if strings.HasPrefix(lower, "sec-websocket-protocol:") {
			protocol = strings.TrimSpace(trimmed[len("sec-websocket-protocol:"):])
		}
	}
	if accept != wantAccept || protocol != "mqtt" {
		_ = conn.Close()
		return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT WebSocket handshake failed.")
	}
	deadline := time.Now().Add(mqttRequestTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	ws := &mqttConn{conn: conn, reader: reader}
	clientID := cred.ClientID
	if clientID == "" {
		clientID = "oomol-connect-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	if err := ws.connect(cred, clientID); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return ws, nil
}

type mqttConn struct {
	conn   net.Conn
	reader *bufio.Reader
}

func (c *mqttConn) close() {
	_ = c.writePacket(14, 0, nil)
	_ = c.conn.Close()
}

func mqttLength(n int) []byte {
	out := []byte{}
	for {
		digit := byte(n % 128)
		n /= 128
		if n > 0 {
			digit |= 0x80
		}
		out = append(out, digit)
		if n == 0 {
			return out
		}
	}
}

func (c *mqttConn) writeFrame(opcode byte, payload []byte) error {
	header := []byte{0x80 | opcode}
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
	_, err := c.conn.Write(append(header, masked...))
	return err
}

func (c *mqttConn) readFrame() (byte, []byte, error) {
	header, err := c.reader.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	lengthByte, err := c.reader.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	masked := lengthByte&0x80 != 0
	length := int(lengthByte & 0x7f)
	switch length {
	case 126:
		var buf [2]byte
		if _, err := io.ReadFull(c.reader, buf[:]); err != nil {
			return 0, nil, err
		}
		length = int(binary.BigEndian.Uint16(buf[:]))
	case 127:
		var buf [8]byte
		if _, err := io.ReadFull(c.reader, buf[:]); err != nil {
			return 0, nil, err
		}
		length = int(binary.BigEndian.Uint64(buf[:]))
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.reader, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(c.reader, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return header & 0x0f, payload, nil
}

func (c *mqttConn) writePacket(packetType, flags byte, body []byte) error {
	frame := []byte{packetType<<4 | flags}
	frame = append(frame, mqttLength(len(body))...)
	frame = append(frame, body...)
	return c.writeFrame(2, frame)
}

func (c *mqttConn) readPacket() (byte, byte, []byte, error) {
	for {
		opcode, frame, err := c.readFrame()
		if err != nil {
			return 0, 0, nil, err
		}
		if opcode == 9 {
			if err := c.writeFrame(10, nil); err != nil {
				return 0, 0, nil, err
			}
			continue
		}
		if opcode != 2 {
			continue
		}
		if len(frame) < 2 {
			return 0, 0, nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker sent an invalid packet.")
		}
		multiplier, remaining, offset := 1, 0, 1
		for {
			if offset >= len(frame) || multiplier > 268435456 {
				return 0, 0, nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker sent an invalid packet.")
			}
			digit := frame[offset]
			offset++
			remaining += int(digit&0x7f) * multiplier
			if digit&0x80 == 0 {
				break
			}
			multiplier *= 128
		}
		if offset+remaining > len(frame) {
			return 0, 0, nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker sent a truncated packet.")
		}
		return frame[0] >> 4, frame[0] & 0x0f, frame[offset : offset+remaining], nil
	}
}

func mqttUTF8(value string) []byte {
	out := make([]byte, 2+len(value))
	binary.BigEndian.PutUint16(out[:2], uint16(len(value)))
	copy(out[2:], value)
	return out
}

func (c *mqttConn) connect(cred mqttCredential, clientID string) error {
	level := byte(4)
	if cred.ProtocolVersion == "5.0" {
		level = 5
	}
	flags := byte(0x02) // clean session
	if cred.Username != "" {
		flags |= 0x80
	}
	if cred.Password != "" {
		flags |= 0x40
	}
	body := mqttUTF8("MQTT")
	body = append(body, level, flags, 0, 30) // keep alive 30s
	if level == 5 {
		body = append(body, 0) // empty CONNECT properties
	}
	body = append(body, mqttUTF8(clientID)...)
	if cred.Username != "" {
		body = append(body, mqttUTF8(cred.Username)...)
	}
	if cred.Password != "" {
		body = append(body, mqttUTF8(cred.Password)...)
	}
	if err := c.writePacket(1, 0, body); err != nil {
		return contract.Errorf(contract.ErrProviderRequest, "MQTT connection failed: %s.", err)
	}
	packetType, _, body, err := c.readPacket()
	if err != nil {
		return contract.Errorf(contract.ErrProviderRequest, "MQTT connection failed: %s.", err)
	}
	if packetType != 2 || len(body) < 2 || body[1] != 0 {
		return contract.Errorf(contract.ErrProviderRequest, "MQTT broker rejected the connection.")
	}
	return nil
}

func mqttReadQoS(input map[string]any) (int, error) {
	qos, ok, err := providers.ProviderOptionalInt(input, "qos")
	if err != nil || !ok {
		return 0, err
	}
	if qos < 0 || qos > 2 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "qos must be 0, 1, or 2.")
	}
	return qos, nil
}

func mqttBoundedInt(input map[string]any, name string, fallback, min, max int) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
	}
	if !ok {
		return fallback, nil
	}
	if value < min || value > max {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be between %d and %d.", name, min, max)
	}
	return value, nil
}

func mqttPayloadEncoding(input map[string]any) (string, error) {
	value := providers.ProviderOptionalString(input, "payloadEncoding")
	ok := value != ""
	if !ok || value == "" {
		return "utf8", nil
	}
	if value != "utf8" && value != "base64" {
		return "", contract.Errorf(contract.ErrInvalidInput, "payloadEncoding must be utf8 or base64.")
	}
	return value, nil
}

func (e *mqttExecutor) publish(ctx context.Context, parsed *url.URL, cred mqttCredential, input map[string]any, secrets []string) (any, error) {
	topic, err := providers.ProviderInputString(input, "topic")
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(topic, "+#") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "topic must not contain MQTT wildcards.")
	}
	payloadText, ok := input["payload"].(string)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "payload is required.")
	}
	encoding, err := mqttPayloadEncoding(input)
	if err != nil {
		return nil, err
	}
	var payload []byte
	if encoding == "base64" {
		payload, err = base64.StdEncoding.DecodeString(payloadText)
		if err != nil || base64.StdEncoding.EncodeToString(payload) != strings.TrimRight(payloadText, "=") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "payload must be valid base64 when payloadEncoding is base64.")
		}
	} else {
		payload = []byte(payloadText)
	}
	qos, err := mqttReadQoS(input)
	if err != nil {
		return nil, err
	}
	retain := false
	if value, ok := input["retain"].(bool); ok {
		retain = value
	}
	conn, err := e.dial(ctx, parsed, cred)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	defer conn.close()

	flags := byte(0)
	if retain {
		flags |= 0x01
	}
	flags |= byte(qos << 1)
	body := mqttUTF8(topic)
	packetID := uint16(1)
	if qos > 0 {
		body = append(body, byte(packetID>>8), byte(packetID))
	}
	if cred.ProtocolVersion == "5.0" {
		body = append(body, 0) // empty PUBLISH properties
	}
	body = append(body, payload...)
	if err := conn.writePacket(3, flags, body); err != nil {
		return nil, err
	}
	acknowledged := qos != 0
	if qos == 1 {
		packetType, _, _, err := conn.readPacket()
		if err != nil {
			return nil, err
		}
		if packetType != 4 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker did not acknowledge the published message.")
		}
	} else if qos == 2 {
		packetType, _, recBody, err := conn.readPacket()
		if err != nil {
			return nil, err
		}
		if packetType != 5 || len(recBody) < 2 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker did not acknowledge the published message.")
		}
		if err := conn.writePacket(6, 0, recBody[:2]); err != nil {
			return nil, err
		}
		packetType, _, _, err = conn.readPacket()
		if err != nil {
			return nil, err
		}
		if packetType != 7 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker did not complete the published message.")
		}
	}
	return map[string]any{
		"topic":                topic,
		"qos":                  qos,
		"retain":               retain,
		"protocolVersion":      cred.ProtocolVersion,
		"deliveryAcknowledged": acknowledged,
	}, nil
}

func (e *mqttExecutor) receive(ctx context.Context, parsed *url.URL, cred mqttCredential, input map[string]any, secrets []string) (any, error) {
	topicFilter, err := providers.ProviderInputString(input, "topicFilter")
	if err != nil {
		return nil, err
	}
	qos, err := mqttReadQoS(input)
	if err != nil {
		return nil, err
	}
	timeoutSeconds, err := mqttBoundedInt(input, "timeoutSeconds", 10, 1, 30)
	if err != nil {
		return nil, err
	}
	maxMessages, err := mqttBoundedInt(input, "maxMessages", 1, 1, 100)
	if err != nil {
		return nil, err
	}
	encoding, err := mqttPayloadEncoding(input)
	if err != nil {
		return nil, err
	}
	conn, err := e.dial(ctx, parsed, cred)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	defer conn.close()
	_ = conn.conn.SetReadDeadline(time.Now().Add(time.Duration(timeoutSeconds) * time.Second))

	subBody := mqttUTF8(topicFilter)
	subBody = append(subBody, 0, 0, byte(qos))
	if err := conn.writePacket(8, 2, subBody); err != nil {
		return nil, err
	}
	packetType, _, subACK, err := conn.readPacket()
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT subscription failed: %s.", err)
	}
	if packetType != 9 || len(subACK) < 3 || subACK[2] == 0x80 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker rejected subscription to %s.", topicFilter)
	}

	messages := make([]map[string]any, 0)
	for len(messages) < maxMessages {
		packetType, flags, body, err := conn.readPacket()
		if err != nil {
			break
		}
		if packetType != 3 {
			continue
		}
		message, err := mqttParsePublish(flags, body, cred.ProtocolVersion, encoding, conn)
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return map[string]any{
		"messages":        messages,
		"timedOut":        len(messages) < maxMessages,
		"protocolVersion": cred.ProtocolVersion,
	}, nil
}

func mqttParsePublish(flags byte, body []byte, protocolVersion, encoding string, conn *mqttConn) (map[string]any, error) {
	offset := 0
	if len(body) < 2 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker sent an invalid PUBLISH packet.")
	}
	topicLen := int(binary.BigEndian.Uint16(body[offset : offset+2]))
	offset += 2
	if offset+topicLen > len(body) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker sent an invalid PUBLISH packet.")
	}
	topic := string(body[offset : offset+topicLen])
	offset += topicLen
	qos := int((flags >> 1) & 0x03)
	packetID := uint16(0)
	if qos > 0 {
		if offset+2 > len(body) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker sent an invalid PUBLISH packet.")
		}
		packetID = binary.BigEndian.Uint16(body[offset : offset+2])
		offset += 2
	}
	if protocolVersion == "5.0" {
		if offset >= len(body) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker sent an invalid PUBLISH packet.")
		}
		propLen := int(body[offset])
		offset += 1 + propLen
		if offset > len(body) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "MQTT broker sent an invalid PUBLISH packet.")
		}
	}
	payload := body[offset:]
	encoded := string(payload)
	if encoding == "base64" {
		encoded = base64.StdEncoding.EncodeToString(payload)
	}
	if qos == 1 && packetID != 0 {
		_ = conn.writePacket(4, 0, []byte{byte(packetID >> 8), byte(packetID)})
	} else if qos == 2 && packetID != 0 {
		id := []byte{byte(packetID >> 8), byte(packetID)}
		_ = conn.writePacket(5, 0, id)
		_ = conn.writePacket(7, 0, id)
	}
	return map[string]any{
		"topic":     topic,
		"payload":   encoded,
		"qos":       qos,
		"retain":    flags&0x01 != 0,
		"duplicate": flags&0x08 != 0,
	}, nil
}
