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
		"100.100.100.200", "198.18.0.1", "2002:7f00:1::1",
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

// BDD provider-egress.feature scenarios 2, 4
func TestProviderPolicyClientRedirectPolicy(t *testing.T) {
	cases := []struct {
		name         string
		allowPrivate bool
		resolvedIP   string
		from         string
		to           string
		wantBlocked  bool
	}{
		{"cross-origin public", true, "93.184.216.34", "https://seq.example.com/api/signals", "https://evil.example.com/api/signals", false},
		{"cross-origin private", true, "10.0.0.5", "http://10.0.0.5/api/signals", "http://10.0.0.6/api/signals", false},
		{"cross-origin private without opt-in", false, "10.0.0.5", "https://seq.example.com/api/signals", "https://evil.example.com/api/signals", true},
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

// BDD provider-egress.feature scenario 3
func TestProviderPolicyClientStripsCrossOriginHeaders(t *testing.T) {
	t.Parallel()

	client := ProviderPolicyClient(&http.Client{}, false, func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	})
	via := httptest.NewRequest(http.MethodGet, "https://seq.example.com/api", nil)
	req := httptest.NewRequest(http.MethodGet, "https://cdn.example.net/api", nil)
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("X-Api-Key", "secret")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Request-Id", "req-1")
	if err := client.CheckRedirect(req, []*http.Request{via}); err != nil {
		t.Fatalf("cross-origin public redirect blocked: %v", err)
	}
	if req.Header.Get("Authorization") != "" || req.Header.Get("X-Api-Key") != "" {
		t.Fatalf("credential headers survived cross-origin redirect: %v", req.Header)
	}
	if req.Header.Get("Accept") != "application/json" || req.Header.Get("X-Request-Id") != "req-1" {
		t.Fatalf("safe headers were dropped: %v", req.Header)
	}
}

func TestProviderPolicyClientGuardsDialAndDNS(t *testing.T) {
	t.Parallel()

	lookups := 0
	resolve := func(string) ([]net.IP, error) {
		lookups++
		return []net.IP{net.ParseIP("10.0.0.5")}, nil
	}
	client := ProviderPolicyClient(&http.Client{}, false, resolve)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://rebind.example/", nil)
	if _, err := client.Do(req); !errors.Is(err, contract.ErrEgressBlocked) {
		t.Fatalf("private DNS answer error = %v, want ErrEgressBlocked", err)
	}
	if lookups != 1 {
		t.Fatalf("resolver called %d times, want 1", lookups)
	}

	ipv6Client := ProviderPolicyClient(&http.Client{}, true)
	ipv6Req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://[fd00:ec2::254]/", nil)
	if _, err := ipv6Client.Do(ipv6Req); !errors.Is(err, contract.ErrEgressBlocked) {
		t.Fatalf("reserved IPv6 target error = %v, want ErrEgressBlocked", err)
	}

	resolvePrivate := func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.5")}, nil
	}
	if err := checkProviderTargetWithPolicy("api.vpn.example", contract.NetworkPolicy{TrustedHosts: []string{".vpn.example"}}, resolvePrivate); err != nil {
		t.Fatalf("trusted host private DNS answer blocked: %v", err)
	}
	if err := checkProviderTargetWithPolicy("api.other.example", contract.NetworkPolicy{TrustedHosts: []string{".vpn.example"}}, resolvePrivate); !errors.Is(err, ErrProxyTargetBlocked) {
		t.Fatalf("untrusted host private DNS answer = %v, want blocked", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestProviderPolicyClientRedirectChainKeepsCredentialsOffCrossOrigin(t *testing.T) {
	t.Parallel()

	var seen []http.Header
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		seen = append(seen, request.Header.Clone())
		switch request.URL.Host {
		case "api.example.com":
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"https://other.example.net/step"}},
				Body:       http.NoBody,
				Request:    request,
			}, nil
		case "other.example.net":
			if request.URL.Path == "/step" {
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": []string{"/final"}},
					Body:       http.NoBody,
					Request:    request,
				}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: request}, nil
		default:
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: request}, nil
		}
	})
	resolve := func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}
	client := ProviderPolicyClient(&http.Client{Transport: transport}, false, resolve)
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api.example.com/start", nil)
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("X-Api-Key", "secret")
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("redirect chain: %v", err)
	}
	_ = response.Body.Close()
	if len(seen) != 3 {
		t.Fatalf("requests = %d, want 3", len(seen))
	}
	for i, header := range seen[1:] {
		if header.Get("Authorization") != "" || header.Get("X-Api-Key") != "" {
			t.Fatalf("hop %d leaked credentials: %v", i+2, header)
		}
		if header.Get("Accept") != "application/json" {
			t.Fatalf("hop %d dropped safe header: %v", i+2, header)
		}
	}
}

func TestProviderPolicyClientHonorsTrustedHostEnv(t *testing.T) {
	t.Setenv(contract.EnvEgressTrustedHosts, ".vpn.example")
	resolvePrivate := func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.5")}, nil
	}
	if err := CheckProviderTarget("api.vpn.example", false, resolvePrivate); err != nil {
		t.Fatalf("trusted host preflight blocked: %v", err)
	}
	if err := CheckProviderTarget("api.other.example", false, resolvePrivate); !errors.Is(err, ErrProxyTargetBlocked) {
		t.Fatalf("untrusted host preflight = %v, want blocked", err)
	}
	resolveLoopback := func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	if err := CheckProviderTarget("api.vpn.example", false, resolveLoopback); !errors.Is(err, ErrProxyTargetBlocked) {
		t.Fatalf("trusted host preflight allowed loopback: %v", err)
	}
}

// BDD provider-egress.feature scenario 1
func TestDoProviderCallUsesContextNetworkPolicy(t *testing.T) {
	t.Parallel()

	ctx := contract.WithNetworkPolicy(t.Context(), contract.NetworkPolicy{})
	_, _, err := DoProviderCall(ctx, &http.Client{}, ProviderCall{
		Method: http.MethodGet,
		URL:    "http://10.0.0.5/private",
	})
	if err == nil {
		t.Fatal("DoProviderCall allowed a private address under a public-only policy")
	}
	_, _, err = DoProviderCall(ctx, &http.Client{}, ProviderCall{
		Method: http.MethodGet,
		URL:    "http://[fd00:ec2::254]/latest/meta-data",
	})
	if err == nil {
		t.Fatal("DoProviderCall allowed an IPv6 metadata address")
	}

}
