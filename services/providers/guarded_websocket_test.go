package providers

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/url"
	"testing"
	"time"

	"app/services/contract"
)

// BDD provider-egress.feature scenario 6
func TestDialGuardedWebSocketPolicy(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		url     string
		ctx     func() bool
		resolve func(string) ([]net.IP, error)
	}{
		{
			name: "private DNS answer",
			url:  "ws://socket.example.com/mqtt",
			resolve: func(string) ([]net.IP, error) {
				return []net.IP{net.ParseIP("10.0.0.5")}, nil
			},
		},
		{
			name: "IPv6 loopback literal",
			url:  "wss://[::1]/mqtt",
		},
		{
			name: "DNS rebinding to loopback",
			url:  "wss://rebind.example.com/mqtt",
			resolve: func(string) ([]net.IP, error) {
				return []net.IP{net.ParseIP("127.0.0.1")}, nil
			},
		},
		{
			name: "trusted host still rejects loopback",
			url:  "wss://socket.vpn.example/mqtt",
			ctx:  func() bool { return true },
			resolve: func(string) ([]net.IP, error) {
				return []net.IP{net.ParseIP("127.0.0.1")}, nil
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			if tc.ctx != nil && tc.ctx() {
				ctx = contract.WithNetworkPolicy(ctx, contract.NetworkPolicy{TrustedHosts: []string{".vpn.example"}})
			}
			_, err := DialGuardedWebSocket(ctx, tc.url, GuardedWebSocketOptions{Resolve: tc.resolve})
			if !errors.Is(err, contract.ErrEgressBlocked) {
				t.Fatalf("DialGuardedWebSocket() error = %v, want ErrEgressBlocked", err)
			}
		})
	}
}

func TestUpgradeWebSocketBoundsResponseHeaders(t *testing.T) {
	t.Parallel()

	parsed, err := url.Parse("ws://socket.example.com/mqtt")
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))

	go func() {
		_, _ = io.WriteString(server, "HTTP/1.1 101 Switching Protocols\r\n")
		_, _ = server.Write(bytes.Repeat([]byte("a"), maxWebSocketResponseHeaderBytes+1))
	}()

	if _, err := upgradeWebSocket(client, parsed, GuardedWebSocketOptions{}); err == nil {
		t.Fatal("upgradeWebSocket() accepted oversized response headers")
	}
}
