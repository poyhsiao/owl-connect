package devtools

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mqttTestCredentials = `{"websocketUrl":"ws://127.0.0.1:1/mqtt","username":"broker-user","password":"broker-secret"}`

type mqttTestPeer struct {
	conn   io.ReadWriteCloser
	reader *bufio.Reader
}

func mqttTestServer(t *testing.T, handler func(*mqttTestPeer)) (*mqttExecutor, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Errorf("hijack unsupported")
			return
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		defer conn.Close()
		key := r.Header.Get("Sec-WebSocket-Key")
		if key == "" || r.Header.Get("Sec-WebSocket-Protocol") != "mqtt" {
			_, _ = io.WriteString(conn, "HTTP/1.1 400 Bad Request\r\n\r\n")
			return
		}
		sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		_, _ = fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\nSec-WebSocket-Protocol: mqtt\r\n\r\n",
			base64.StdEncoding.EncodeToString(sum[:]))
		peer := &mqttTestPeer{conn: conn, reader: rw.Reader}
		handler(peer)
	}))
	t.Cleanup(server.Close)
	executor := NewMqttExecutor()
	executor.allowPrivateNetwork = true
	return executor, "ws" + strings.TrimPrefix(server.URL, "http") + "/mqtt"
}

func (p *mqttTestPeer) writePacket(packetType, flags byte, body []byte) error {
	packet := []byte{packetType<<4 | flags}
	packet = append(packet, mqttLength(len(body))...)
	packet = append(packet, body...)
	frame := []byte{0x82}
	frame = append(frame, mqttLength(len(packet))...)
	frame = append(frame, packet...)
	_, err := p.conn.Write(frame)
	return err
}

func (p *mqttTestPeer) readPacket() (byte, byte, []byte, error) {
	opcode, frame, err := (&mqttConn{reader: p.reader}).readFrame()
	if err != nil || opcode != 2 || len(frame) < 2 {
		return 0, 0, nil, fmt.Errorf("invalid MQTT websocket frame: %v", err)
	}
	multiplier, remaining, offset := 1, 0, 1
	for {
		digit := frame[offset]
		offset++
		remaining += int(digit&0x7f) * multiplier
		if digit&0x80 == 0 {
			break
		}
		multiplier *= 128
	}
	if offset+remaining > len(frame) {
		return 0, 0, nil, fmt.Errorf("truncated MQTT packet")
	}
	return frame[0] >> 4, frame[0] & 0x0f, frame[offset : offset+remaining], nil
}

func mqttTestReadString(body []byte, offset int) (string, int) {
	if offset+2 > len(body) {
		return "", len(body)
	}
	length := int(binary.BigEndian.Uint16(body[offset : offset+2]))
	offset += 2
	if offset+length > len(body) {
		return "", len(body)
	}
	return string(body[offset : offset+length]), offset + length
}

func TestMqttPublishAndReceive(t *testing.T) {
	t.Parallel()
	t.Run("publish_message", func(t *testing.T) {
		var gotTopic, gotPayload, gotUser, gotPass string
		var gotQoS byte
		var gotRetain bool
		executor, wsURL := mqttTestServer(t, func(p *mqttTestPeer) {
			packetType, _, body, err := p.readPacket()
			if err != nil || packetType != 1 {
				t.Errorf("expected CONNECT, got type=%d err=%v", packetType, err)
				return
			}
			_, offset := mqttTestReadString(body, 0) // protocol name
			offset += 4                              // level, flags, keepalive(2)
			clientID, offset := mqttTestReadString(body, offset)
			if clientID == "" {
				t.Errorf("missing client ID")
			}
			gotUser, offset = mqttTestReadString(body, offset)
			gotPass, _ = mqttTestReadString(body, offset)
			_ = p.writePacket(2, 0, []byte{0, 0})

			packetType, pubFlags, body, err := p.readPacket()
			if err != nil || packetType != 3 {
				t.Errorf("expected PUBLISH, got type=%d err=%v", packetType, err)
				return
			}
			gotRetain = pubFlags&0x01 != 0
			gotQoS = (pubFlags >> 1) & 0x03
			gotTopic, offset = mqttTestReadString(body, 0)
			if gotQoS > 0 {
				offset += 2
			}
			gotPayload = string(body[offset:])
			_ = p.writePacket(4, 0, []byte{0, 1})
			_, _, _, _ = p.readPacket() // DISCONNECT
		})
		creds := fmt.Sprintf(`{"websocketUrl":%q,"username":"broker-user","password":"broker-secret"}`, wsURL)
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "mqtt.publish_message",
			Credentials: creds,
			Input: map[string]any{
				"topic": "devices/1/state", "payload": "hello", "qos": 1, "retain": true,
			},
		})
		if err != nil {
			t.Fatalf("publish_message: %v", err)
		}
		if gotTopic != "devices/1/state" || gotPayload != "hello" || gotQoS != 1 || !gotRetain ||
			gotUser != "broker-user" || gotPass != "broker-secret" {
			t.Fatalf("unexpected broker packets: topic=%q payload=%q qos=%d retain=%v user=%q pass=%q",
				gotTopic, gotPayload, gotQoS, gotRetain, gotUser, gotPass)
		}
		record, ok := result.(map[string]any)
		if !ok || record["deliveryAcknowledged"] != true || record["protocolVersion"] != "3.1.1" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("receive_messages", func(t *testing.T) {
		executor, wsURL := mqttTestServer(t, func(p *mqttTestPeer) {
			packetType, _, _, err := p.readPacket()
			if err != nil || packetType != 1 {
				t.Errorf("expected CONNECT, got %d %v", packetType, err)
				return
			}
			_ = p.writePacket(2, 0, []byte{0, 0})
			packetType, _, _, err = p.readPacket()
			if err != nil || packetType != 8 {
				t.Errorf("expected SUBSCRIBE, got %d %v", packetType, err)
				return
			}
			_ = p.writePacket(9, 0, []byte{0, 1, 1})
			publish := mqttUTF8("sensor/temp")
			publish = append(publish, 0, 2)
			publish = append(publish, []byte("23C")...)
			_ = p.writePacket(3, 0x02, publish) // qos 1
			packetType, _, _, err = p.readPacket()
			if err != nil || packetType != 4 {
				t.Errorf("expected PUBACK, got %d %v", packetType, err)
			}
			_, _, _, _ = p.readPacket() // DISCONNECT
		})
		creds := fmt.Sprintf(`{"websocketUrl":%q}`, wsURL)
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "mqtt.receive_messages",
			Credentials: creds,
			Input:       map[string]any{"topicFilter": "sensor/#", "qos": 1, "timeoutSeconds": 2, "maxMessages": 1},
		})
		if err != nil {
			t.Fatalf("receive_messages: %v", err)
		}
		record, ok := result.(map[string]any)
		if !ok || record["timedOut"] != false {
			t.Fatalf("result = %#v", result)
		}
		messages, ok := record["messages"].([]map[string]any)
		if !ok || len(messages) != 1 || messages[0]["topic"] != "sensor/temp" || messages[0]["payload"] != "23C" {
			t.Fatalf("messages = %#v", record["messages"])
		}
	})
}

func TestMqttValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := NewMqttExecutor()
	executor.allowPrivateNetwork = true

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mqtt.publish_message", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mqtt.publish_message", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mqtt.publish_message", Credentials: `{"websocketUrl":"http://example.com/mqtt"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mqtt.publish_message", Credentials: `{"websocketUrl":"ws://example.com/mqtt","password":"secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mqtt.unknown", Credentials: mqttTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mqtt.publish_message", Credentials: mqttTestCredentials,
		Input: map[string]any{"topic": "a/#", "payload": "x"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mqtt.publish_message", Credentials: mqttTestCredentials,
		Input: map[string]any{"topic": "a/b", "payload": "x", "payloadEncoding": "base64"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mqtt.receive_messages", Credentials: mqttTestCredentials,
		Input: map[string]any{"topicFilter": "a/b", "timeoutSeconds": 31},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	blocked := NewMqttExecutor()
	blocked.allowPrivateNetwork = false
	_, err = blocked.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mqtt.publish_message", Credentials: mqttTestCredentials,
		Input: map[string]any{"topic": "a/b", "payload": "x"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	rejected, wsURL := mqttTestServer(t, func(p *mqttTestPeer) {
		_, _, _, _ = p.readPacket() // CONNECT
		_ = p.writePacket(2, 0, []byte{0, 5})
	})
	_, err = rejected.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "mqtt.publish_message",
		Credentials: fmt.Sprintf(`{"websocketUrl":%q,"username":"u","password":"broker-secret"}`, wsURL),
		Input:       map[string]any{"topic": "a/b", "payload": "x"},
	})
	if err == nil || strings.Contains(err.Error(), "broker-secret") || strings.Contains(err.Error(), wsURL) {
		t.Fatalf("error leaked secret: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
}
