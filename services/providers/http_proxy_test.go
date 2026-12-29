package providers

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
)

func TestProxyTargetRejectsPrivateAddresses(t *testing.T) {
	executor := &HTTPProxyExecutor{}
	for _, host := range []string{
		"127.0.0.1", "10.1.2.3", "192.168.1.1", "172.16.0.1",
		"169.254.169.254", "0.0.0.0", "::1", "fc00::1", "fe80::1",
	} {
		if err := executor.checkProxyTarget(host); !errors.Is(err, ErrProxyTargetBlocked) {
			t.Fatalf("checkProxyTarget(%q) = %v, want blocked", host, err)
		}
	}

	executor.Resolve = func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	if err := executor.checkProxyTarget("rebind.example"); !errors.Is(err, ErrProxyTargetBlocked) {
		t.Fatalf("resolved loopback = %v, want blocked", err)
	}
}

func TestHTTPProxyExecutorRejectsNonJSONCredential(t *testing.T) {
	executor := NewHTTPProxyExecutor()
	_, err := executor.Proxy(context.Background(), contract.ProxyRequest{Method: http.MethodGet, Path: "/", Credentials: "not json"})
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) {
		t.Fatalf("error = %v, want a contract.RuntimeError", err)
	}
	if runtimeError.Code != contract.ErrCredentialInvalid.Code || runtimeError.Status != contract.ErrCredentialInvalid.Status {
		t.Fatalf("error = %s/%d, want %s/%d", runtimeError.Code, runtimeError.Status, contract.ErrCredentialInvalid.Code, contract.ErrCredentialInvalid.Status)
	}
}

func TestProxyRedirectPolicyRechecksTarget(t *testing.T) {
	executor := &HTTPProxyExecutor{}
	private := httptest.NewRequest("GET", "http://10.0.0.5/admin", nil)
	if err := executor.redirectPolicy(private, nil); !errors.Is(err, ErrProxyTargetBlocked) {
		t.Fatalf("redirect to private = %v, want blocked", err)
	}

	public := httptest.NewRequest("GET", "http://93.184.216.34/", nil)
	if err := executor.redirectPolicy(public, nil); err != nil {
		t.Fatalf("redirect to public = %v, want allowed", err)
	}
}

func TestProviderPolicyClientRedirectPolicy(t *testing.T) {
	cases := []struct {
		name         string
		allowPrivate bool
		resolvedIP   string
		from         string
		to           string
		wantBlocked  bool
	}{
		{"cross-origin", true, "93.184.216.34", "https://seq.example.com/api/signals", "https://evil.example.com/api/signals", true},
		{"cross-origin private", true, "10.0.0.5", "http://10.0.0.5/api/signals", "http://10.0.0.6/api/signals", true},
		{"downgrade without opt-in", false, "93.184.216.34", "https://seq.example.com/api/signals", "http://seq.example.com/api/signals", true},
		{"downgrade with opt-in", true, "93.184.216.34", "https://seq.example.com/api/signals", "http://seq.example.com/api/signals", true},
		{"same-origin https", false, "93.184.216.34", "https://seq.example.com/api/signals", "https://seq.example.com/api/signals/", false},
		{"same-origin private http", true, "10.0.0.5", "http://10.0.0.5/api/signals", "http://10.0.0.5/api/signals/", false},
		{"same-origin loopback always blocked", true, "127.0.0.1", "http://127.0.0.1/api/signals", "http://127.0.0.1/api/signals/", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resolve := func(string) ([]net.IP, error) {
				return []net.IP{net.ParseIP(tc.resolvedIP)}, nil
			}
			client := ProviderPolicyClient(&http.Client{}, tc.allowPrivate, resolve)
			via := httptest.NewRequest(http.MethodGet, tc.from, nil)
			req := httptest.NewRequest(http.MethodGet, tc.to, nil)
			err := client.CheckRedirect(req, []*http.Request{via})
			if tc.wantBlocked && err == nil {
				t.Fatal("redirect allowed, want blocked")
			}
			if !tc.wantBlocked && err != nil {
				t.Fatalf("redirect blocked: %v", err)
			}
		})
	}
}
