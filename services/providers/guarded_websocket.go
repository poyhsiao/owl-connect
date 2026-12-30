package providers

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
)

// GuardedWebSocketOptions configures one guarded WebSocket handshake.
type GuardedWebSocketOptions struct {
	// AllowPrivateNetwork keeps the provider's legacy self-hosted opt-in: the
	// host policy is skipped entirely, matching CheckPublicProviderTarget guards.
	AllowPrivateNetwork bool
	Resolve             func(string) ([]net.IP, error)
	Subprotocols        []string
	Timeout             time.Duration
}

// GuardedWebSocket is an upgraded WebSocket connection.
type GuardedWebSocket struct {
	Conn   net.Conn
	Reader *bufio.Reader
}

// DialGuardedWebSocket opens a ws/wss connection under the shared provider
// egress policy. Without the private-network opt-in the target is validated
// and dialed by pinned IP so DNS rebinding cannot swap a screened name.
func DialGuardedWebSocket(ctx context.Context, rawURL string, options GuardedWebSocketOptions) (*GuardedWebSocket, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "ws" && parsed.Scheme != "wss") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "WebSocket URL must be a valid ws or wss URL.")
	}
	host := parsed.Hostname()
	if host == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "WebSocket URL must include a host.")
	}
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "wss" {
			port = "443"
		} else {
			port = "80"
		}
	}
	timeout := options.Timeout
	if timeout <= 0 {
		timeout = ProviderRequestTimeout
	}
	dialer := &net.Dialer{Timeout: timeout}
	var conn net.Conn
	if options.AllowPrivateNetwork {
		conn, err = dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	} else {
		policy := contract.EnvNetworkPolicy()
		if bound, ok := contract.NetworkPolicyFromContext(ctx); ok {
			policy = bound
		}
		ips, resolveErr := contract.ResolveEgressHost(host, policy, options.Resolve)
		if resolveErr != nil {
			return nil, resolveErr
		}
		var lastErr error
		for _, ip := range ips {
			conn, lastErr = dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
			if lastErr == nil {
				break
			}
		}
		if conn == nil {
			if lastErr == nil {
				lastErr = contract.ErrEgressBlocked
			}
			return nil, lastErr
		}
	}
	if conn == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WebSocket connection failed.")
	}
	if options.Timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(options.Timeout))
	}

	if parsed.Scheme == "wss" {
		secure := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		if err := secure.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("tls handshake %s: %w", host, err)
		}
		conn = secure
	}

	ws, err := upgradeWebSocket(conn, parsed, options)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}

	return ws, nil
}

// maxWebSocketResponseHeaderBytes matches the net/http transport's response
// header ceiling, which Home Assistant's upgrade previously inherited.
const maxWebSocketResponseHeaderBytes = 10 << 20

func readHeaderLine(reader *bufio.Reader, budget *int) (string, error) {
	var line []byte
	for {
		chunk, err := reader.ReadSlice('\n')
		if len(chunk) > *budget-len(line) {
			return "", errors.New("WebSocket handshake failed")
		}
		line = append(line, chunk...)
		if err == nil {
			*budget -= len(line)
			return string(line), nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return "", errors.New("WebSocket handshake failed")
		}
	}
}

func upgradeWebSocket(conn net.Conn, parsed *url.URL, options GuardedWebSocketOptions) (*GuardedWebSocket, error) {
	key := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("websocket key: %w", err)
	}
	keyHeader := base64.StdEncoding.EncodeToString(key)
	sum := sha1.Sum([]byte(keyHeader + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	wantAccept := base64.StdEncoding.EncodeToString(sum[:])

	path := parsed.RequestURI()
	if path == "" {
		path = "/"
	}
	var request strings.Builder
	fmt.Fprintf(&request, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n",
		path, parsed.Host, keyHeader)
	if len(options.Subprotocols) > 0 {
		fmt.Fprintf(&request, "Sec-WebSocket-Protocol: %s\r\n", strings.Join(options.Subprotocols, ", "))
	}
	request.WriteString("\r\n")
	if _, err := io.WriteString(conn, request.String()); err != nil {
		return nil, fmt.Errorf("websocket handshake: %w", err)
	}

	reader := bufio.NewReader(conn)
	budget := maxWebSocketResponseHeaderBytes
	statusLine, err := readHeaderLine(reader, &budget)
	if err != nil || !strings.Contains(statusLine, "101") {
		return nil, errors.New("WebSocket handshake failed")
	}
	accept, protocol := "", ""
	for {
		line, err := readHeaderLine(reader, &budget)
		if err != nil {
			return nil, errors.New("WebSocket handshake failed")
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
	if accept != wantAccept {
		return nil, errors.New("WebSocket handshake failed")
	}
	if len(options.Subprotocols) > 0 && !containsString(options.Subprotocols, protocol) {
		return nil, errors.New("WebSocket handshake failed")
	}

	return &GuardedWebSocket{Conn: conn, Reader: reader}, nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}

	return false
}
