package contract

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestClassifyIP(t *testing.T) {
	cases := []struct {
		address string
		want    IPClass
	}{
		{"127.0.0.1", IPAlwaysBlocked},
		{"169.254.169.254", IPAlwaysBlocked},
		{"100.100.100.200", IPAlwaysBlocked},
		{"0.0.0.0", IPAlwaysBlocked},
		{"203.0.113.5", IPAlwaysBlocked},
		{"10.0.0.5", IPPrivate},
		{"100.64.0.1", IPPrivate},
		{"172.16.0.2", IPPrivate},
		{"192.168.1.1", IPPrivate},
		{"198.18.0.196", IPVPNMapped},
		{"93.184.216.34", IPPublic},
		{"::", IPAlwaysBlocked},
		{"::1", IPAlwaysBlocked},
		{"fe80::1", IPAlwaysBlocked},
		{"fd00:ec2::254", IPAlwaysBlocked},
		{"2001:db8::1", IPAlwaysBlocked},
		{"100::1", IPAlwaysBlocked},
		{"64:ff9b:1::1", IPAlwaysBlocked},
		{"2001:2::1", IPAlwaysBlocked},
		{"3fff::1", IPAlwaysBlocked},
		{"5f00::1", IPAlwaysBlocked},
		{"fd00::1", IPPrivate},
		{"fec0::1", IPPrivate},
		{"::ffff:169.254.169.254", IPAlwaysBlocked},
		{"::ffff:10.0.0.5", IPPrivate},
		{"::ffff:198.18.0.196", IPVPNMapped},
		{"::ffff:8.8.8.8", IPPublic},
		{"64:ff9b::7f00:1", IPAlwaysBlocked},
		{"2002:c0a8:101::1", IPPrivate},
		{"2001:0:808:808:0:0:5601:5601", IPAlwaysBlocked},
		{"2001:0:808:808:0:0:80ff:fffe", IPAlwaysBlocked},
		{"2001:0:808:808:0:0:39ed:ff3b", IPVPNMapped},
		{"2001:0:808:808:0:0:f5ff:fffa", IPPrivate},
		{"2001:0:808:808:0:0:f7f7:f7f7", IPPublic},
		{"2606:4700:4700::1111", IPPublic},
		{"not-an-ip", IPAlwaysBlocked},
	}
	for _, tc := range cases {
		if got := ClassifyIP(net.ParseIP(tc.address)); got != tc.want {
			t.Errorf("ClassifyIP(%q) = %s, want %s", tc.address, got, tc.want)
		}
	}
}

func TestNetworkPolicyContext(t *testing.T) {
	ctx := WithNetworkPolicy(context.Background(), NetworkPolicy{AllowPrivateNetwork: true, TrustedHosts: []string{".corp.example"}})
	policy, ok := NetworkPolicyFromContext(ctx)
	if !ok || !policy.AllowPrivateNetwork || !policy.IsTrustedHost("api.corp.example") {
		t.Fatalf("policy = %+v ok = %v", policy, ok)
	}

	if _, ok := NetworkPolicyFromContext(context.Background()); ok {
		t.Fatal("background context unexpectedly carries a network policy")
	}
}

func TestParseEgressPolicyFlags(t *testing.T) {
	for _, value := range []string{"1", "true", "TRUE", "yes", "on", " 1 "} {
		if !ParsePrivateNetworkAccessFlag(value) {
			t.Errorf("ParsePrivateNetworkAccessFlag(%q) = false", value)
		}
	}
	for _, value := range []string{"", "0", "off", "no", "maybe"} {
		if ParsePrivateNetworkAccessFlag(value) {
			t.Errorf("ParsePrivateNetworkAccessFlag(%q) = true", value)
		}
	}

	hosts := ParseEgressTrustedHosts(" .Feishu.CN ,api.example.com,, . ,")
	if len(hosts) != 2 || hosts[0] != ".feishu.cn" || hosts[1] != "api.example.com" {
		t.Fatalf("hosts = %#v", hosts)
	}
}

func TestValidateEgressHostLiteral(t *testing.T) {
	policy := NetworkPolicy{}
	cases := []struct {
		host    string
		blocked bool
	}{
		{host: "api.example.com"},
		{host: "0xdeadbeef.example"},
		{host: "93.184.216.34"},
		{host: "2606:4700:4700::1111"},
		{host: "127.0.0.1", blocked: true},
		{host: "64:ff9b::7f00:1", blocked: true},
		{host: "2130706433", blocked: true},
		{host: "0x7f000001", blocked: true},
		{host: "0x7f.0.0.1", blocked: true},
		{host: "100.100.100.200", blocked: true},
		{host: "metadata", blocked: true},
		{host: "instance-data", blocked: true},
		{host: "api.internal", blocked: true},
	}
	for _, tc := range cases {
		t.Run(tc.host, func(t *testing.T) {
			err := ValidateEgressHostLiteral(tc.host, policy)
			if tc.blocked && !errors.Is(err, ErrEgressBlocked) {
				t.Fatalf("ValidateEgressHostLiteral(%q) = %v, want blocked", tc.host, err)
			}
			if !tc.blocked && err != nil {
				t.Fatalf("ValidateEgressHostLiteral(%q) error = %v", tc.host, err)
			}
		})
	}
}

func TestResolveEgressHostTiers(t *testing.T) {
	list := func(ips ...string) func(string) ([]net.IP, error) {
		return func(string) ([]net.IP, error) {
			out := make([]net.IP, 0, len(ips))
			for _, ip := range ips {
				out = append(out, net.ParseIP(ip))
			}
			return out, nil
		}
	}
	cases := []struct {
		name    string
		host    string
		policy  NetworkPolicy
		resolve func(string) ([]net.IP, error)
		blocked bool
	}{
		{name: "public host", host: "api.example.com", resolve: list("93.184.216.34")},
		{name: "private host", host: "api.example.com", resolve: list("10.0.0.5"), blocked: true},
		{name: "private opt in", host: "api.example.com", policy: NetworkPolicy{AllowPrivateNetwork: true}, resolve: list("10.0.0.5")},
		{name: "loopback opt in", host: "api.localhost", policy: NetworkPolicy{AllowPrivateNetwork: true}, resolve: list("127.0.0.1"), blocked: true},
		{name: "metadata host", host: "metadata.google.internal", policy: NetworkPolicy{AllowPrivateNetwork: true}, blocked: true},
		{name: "internal host with custom resolver", host: "instance-data.ec2.internal", resolve: list("93.184.216.34"), blocked: true},
		{name: "IPv6 loopback", host: "api.example.com", resolve: list("::1"), blocked: true},
		{name: "IPv6 ULA opt in", host: "api.example.com", policy: NetworkPolicy{AllowPrivateNetwork: true}, resolve: list("fd00::1")},
		{name: "vpn mapped blocked by private opt in", host: "api.example.com", policy: NetworkPolicy{AllowPrivateNetwork: true}, resolve: list("198.18.0.196"), blocked: true},
		{name: "trusted host allows vpn mapped", host: "api.feishu.cn", policy: NetworkPolicy{TrustedHosts: []string{".feishu.cn"}}, resolve: list("198.18.0.196")},
		{name: "trusted host exact", host: "api.example.com", policy: NetworkPolicy{TrustedHosts: []string{"api.example.com"}}, resolve: list("10.0.0.5")},
		{name: "trusted host never allows loopback", host: "api.feishu.cn", policy: NetworkPolicy{TrustedHosts: []string{".feishu.cn"}}, resolve: list("127.0.0.1"), blocked: true},
		{name: "any blocked answer rejects host", host: "api.example.com", resolve: list("93.184.216.34", "10.0.0.5"), blocked: true},
		{name: "literal private", host: "10.0.0.5", blocked: true},
		{name: "literal private opt in", host: "10.0.0.5", policy: NetworkPolicy{AllowPrivateNetwork: true}},
		{name: "scoped IPv6 loopback literal", host: "::1%lo", blocked: true},
		{name: "scoped IPv6 link-local literal", host: "fe80::1%eth0", blocked: true},
		{name: "scoped IPv6 metadata literal", host: "fd00:ec2::254%lo", blocked: true},
		{name: "scoped IPv6 private literal", host: "fd00::1%lo", blocked: true},
		{name: "scoped IPv6 private literal opt in", host: "fd00::1%lo", policy: NetworkPolicy{AllowPrivateNetwork: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ips, err := ResolveEgressHost(tc.host, tc.policy, tc.resolve)
			if tc.blocked {
				if !errors.Is(err, ErrEgressBlocked) {
					t.Fatalf("ResolveEgressHost() = %v, %v; want blocked", ips, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveEgressHost() error = %v", err)
			}
			if len(ips) == 0 {
				t.Fatal("ResolveEgressHost() returned no addresses")
			}
		})
	}
}
