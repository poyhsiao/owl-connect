package contract

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"
)

// ErrEgressBlocked reports a provider egress target rejected by the network
// policy (loopback, private, metadata, reserved, or untrusted DNS answer).
var ErrEgressBlocked = errors.New("egress target is not allowed")

const (
	EnvAllowPrivateNetwork = "OOMOL_CONNECT_ALLOW_PRIVATE_NETWORK"
	EnvEgressTrustedHosts  = "OOMOL_CONNECT_EGRESS_TRUSTED_HOSTS"
)

// NetworkPolicy is the per-request egress permission bound by the runtime.
// Provider code must never build it from provider input.
type NetworkPolicy struct {
	AllowPrivateNetwork bool
	TrustedHosts        []string
}

// IPClass classifies one resolved address into the egress tiers.
type IPClass string

const (
	IPPublic        IPClass = "public"
	IPPrivate       IPClass = "private"
	IPVPNMapped     IPClass = "vpn-mapped"
	IPAlwaysBlocked IPClass = "always-blocked"
)

type networkPolicyContextKey struct{}
type egressResolveContextKey struct{}

// WithEgressResolve binds a resolver override to ctx. Production never calls
// this; it is the internal seam that lets provider tests dial loopback servers
// while validating a public hostname.
func WithEgressResolve(ctx context.Context, resolve func(string) ([]net.IP, error)) context.Context {
	return context.WithValue(ctx, egressResolveContextKey{}, resolve)
}

// EgressResolveFromContext returns the test resolver override, if any.
func EgressResolveFromContext(ctx context.Context) func(string) ([]net.IP, error) {
	resolve, _ := ctx.Value(egressResolveContextKey{}).(func(string) ([]net.IP, error))
	return resolve
}

// WithNetworkPolicy binds policy to ctx for the work that follows.
func WithNetworkPolicy(ctx context.Context, policy NetworkPolicy) context.Context {
	return context.WithValue(ctx, networkPolicyContextKey{}, policy)
}

// NetworkPolicyFromContext returns the bound runtime policy when present.
func NetworkPolicyFromContext(ctx context.Context) (NetworkPolicy, bool) {
	policy, ok := ctx.Value(networkPolicyContextKey{}).(NetworkPolicy)
	return policy, ok
}

// EnsureNetworkPolicy binds the deployment policy unless a caller already bound
// a per-request policy.
func EnsureNetworkPolicy(ctx context.Context) context.Context {
	if _, ok := NetworkPolicyFromContext(ctx); ok {
		return ctx
	}

	return WithNetworkPolicy(ctx, EnvNetworkPolicy())
}

// EnvNetworkPolicy reads the deployment egress flags.
func EnvNetworkPolicy() NetworkPolicy {
	return NetworkPolicy{
		AllowPrivateNetwork: ParsePrivateNetworkAccessFlag(os.Getenv(EnvAllowPrivateNetwork)),
		TrustedHosts:        ParseEgressTrustedHosts(os.Getenv(EnvEgressTrustedHosts)),
	}
}

// ParsePrivateNetworkAccessFlag accepts only explicit truthy values.
func ParsePrivateNetworkAccessFlag(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// ParseEgressTrustedHosts parses the comma-separated trusted host list.
func ParseEgressTrustedHosts(value string) []string {
	if value == "" {
		return nil
	}
	entries := make([]string, 0)
	for _, raw := range strings.Split(value, ",") {
		entry := normalizeHost(raw)
		if entry == "" || entry == "." {
			continue
		}
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		return nil
	}

	return entries
}

// IsTrustedHost reports whether host is covered by the policy's trusted list.
// A leading dot matches the domain and its subdomains.
func (p NetworkPolicy) IsTrustedHost(host string) bool {
	host = normalizeHost(host)
	if host == "" {
		return false
	}
	for _, raw := range p.TrustedHosts {
		entry := normalizeHost(raw)
		if entry == "" || entry == "." {
			continue
		}
		if strings.HasPrefix(entry, ".") {
			if host == strings.TrimPrefix(entry, ".") || strings.HasSuffix(host, entry) {
				return true
			}
			continue
		}
		if host == entry {
			return true
		}
	}

	return false
}

func normalizeHost(value string) string {
	host := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	for strings.HasSuffix(host, ".") {
		host = strings.TrimSuffix(host, ".")
	}

	return host
}

// ValidateEgressHostLiteral checks hostname literal rules and IP literals
// against policy without DNS. It is the shared first gate for URL validation,
// DNS resolution and dialing.
func ValidateEgressHostLiteral(host string, policy NetworkPolicy) error {
	return validateEgressHostLiteral(host, policy, false)
}

func validateEgressHostLiteral(host string, policy NetworkPolicy, customResolve bool) error {
	clean := normalizeHost(host)
	if clean == "" || cloudMetadataHostnames[clean] {
		return ErrEgressBlocked
	}
	if addr, err := netip.ParseAddr(clean); err == nil {
		class := classifyAddr(addr.Unmap())
		if !classAllowed(class, policy.AllowPrivateNetwork, policy.IsTrustedHost(clean)) {
			return ErrEgressBlocked
		}
		return nil
	}
	if !customResolve && localHostnames[clean] {
		return ErrEgressBlocked
	}
	for _, suffix := range localHostnameSuffixes {
		if strings.HasSuffix(clean, suffix) {
			return ErrEgressBlocked
		}
	}
	if !policy.AllowPrivateNetwork {
		for _, suffix := range privateHostnameSuffixes {
			if strings.HasSuffix(clean, suffix) {
				return ErrEgressBlocked
			}
		}
	}
	if nonCanonicalNumericHost(clean) {
		return ErrEgressBlocked
	}

	return nil
}

// ResolveEgressHost validates the hostname literal rules and every resolved
// address against policy. It returns the validated addresses so a caller can
// dial them directly (DNS pinning). A blocked target returns ErrEgressBlocked;
// a resolver failure returns the resolver error.
func ResolveEgressHost(host string, policy NetworkPolicy, resolve func(string) ([]net.IP, error)) ([]net.IP, error) {
	clean := normalizeHost(host)
	// A custom resolver is the test seam that maps a hostname to a controlled
	// IP; production always passes nil and rejects bare localhost hostnames.
	if err := validateEgressHostLiteral(clean, policy, resolve != nil); err != nil {
		return nil, err
	}

	if resolve == nil {
		if addr, err := netip.ParseAddr(clean); err == nil {
			return []net.IP{net.IP(addr.Unmap().AsSlice())}, nil
		}
		resolve = net.LookupIP
	}
	ips, err := resolve(clean)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, ErrEgressBlocked
	}
	trusted := policy.IsTrustedHost(clean)
	for _, ip := range ips {
		class := ClassifyIP(ip)
		if !classAllowed(class, policy.AllowPrivateNetwork, trusted) {
			return nil, ErrEgressBlocked
		}
	}

	return ips, nil
}

// DialEgress validates host under policy and dials only the validated addresses,
// pinning DNS so a second lookup cannot rebind to a blocked address. resolve is
// an internal seam for tests; nil uses the system resolver with a 3s timeout.
func DialEgress(ctx context.Context, network, host, port string, policy NetworkPolicy, dialer *net.Dialer, resolve func(string) ([]net.IP, error)) (net.Conn, error) {
	if err := ValidateEgressHostLiteral(host, policy); err != nil {
		return nil, err
	}
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if resolve == nil {
		resolve = func(name string) ([]net.IP, error) {
			if addr, err := netip.ParseAddr(name); err == nil {
				return []net.IP{net.IP(addr.Unmap().AsSlice())}, nil
			}
			addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, name)
			if err != nil {
				return nil, err
			}
			out := make([]net.IP, 0, len(addrs))
			for _, a := range addrs {
				out = append(out, a.IP)
			}
			return out, nil
		}
	}
	ips, err := ResolveEgressHost(host, policy, resolve)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, ip := range ips {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		return nil, ErrEgressBlocked
	}

	return nil, lastErr
}

// nonCanonicalNumericHost rejects integer, hex and shorthand IPv4 forms that
// some resolvers accept even though net.ParseIP does not. Callers check valid
// IP literals first.
func nonCanonicalNumericHost(host string) bool {
	if host == "" {
		return false
	}
	for _, part := range strings.Split(host, ".") {
		if part == "" {
			return false
		}
		if strings.HasPrefix(part, "0x") {
			rest := part[2:]
			if rest == "" {
				return false
			}
			for _, r := range rest {
				if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
					return false
				}
			}
			continue
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

func classAllowed(class IPClass, allowPrivate, trustedHost bool) bool {
	switch class {
	case IPPublic:
		return true
	case IPAlwaysBlocked:
		return false
	case IPPrivate:
		return allowPrivate || trustedHost
	case IPVPNMapped:
		return trustedHost
	default:
		return false
	}
}

var (
	localHostnames = map[string]bool{
		"localhost": true, "localhost.localdomain": true, "ip6-localhost": true, "ip6-loopback": true,
	}
	cloudMetadataHostnames = map[string]bool{
		"instance-data": true, "instance-data.ec2.internal": true, "metadata": true,
		"metadata.google.internal": true, "metadata.goog": true,
	}
	localHostnameSuffixes   = []string{".localhost", ".localdomain"}
	privateHostnameSuffixes = []string{".local", ".internal", ".home", ".lan"}
)

// ClassifyIP classifies one resolved IPv4 or IPv6 address for the shared
// egress policy. IPv6 ranges embedding IPv4 inherit the embedded classification;
// unparseable input fails closed.
func ClassifyIP(ip net.IP) IPClass {
	if ip == nil {
		return IPAlwaysBlocked
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return IPAlwaysBlocked
	}
	addr = addr.Unmap()

	return classifyAddr(addr)
}

func classifyAddr(addr netip.Addr) IPClass {
	// Zoned addresses never match netip.Prefix.Contains, so drop the zone
	// before tier checks; the interface name is not part of the address.
	addr = addr.WithZone("")
	if addr.Is4() {
		return classifyV4(addr.As4())
	}
	bytes := addr.As16()
	if v6Reserved(addr) {
		return IPAlwaysBlocked
	}
	if v6Private(addr) {
		return IPPrivate
	}
	if v4, ok := embeddedIPv4(bytes); ok {
		return classifyV4(v4)
	}
	if teredo, ok := teredoClass(bytes); ok {
		return teredo
	}

	return IPPublic
}

func classifyV4(v4 [4]byte) IPClass {
	addr := netip.AddrFrom4(v4)
	if v4Reserved(addr) {
		return IPAlwaysBlocked
	}
	if v4VPNMapped(addr) {
		return IPVPNMapped
	}
	if v4Private(addr) {
		return IPPrivate
	}

	return IPPublic
}

var (
	v4ReservedPrefixes = prefixes(
		"0.0.0.0/8", "100.100.100.200/32", "127.0.0.0/8", "169.254.0.0/16",
		"192.0.0.0/24", "192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24",
		"224.0.0.0/4", "240.0.0.0/4",
	)
	v4VPNMappedPrefixes = prefixes("198.18.0.0/15")
	v4PrivatePrefixes   = prefixes("10.0.0.0/8", "100.64.0.0/10", "172.16.0.0/12", "192.168.0.0/16")
	v6ReservedPrefixes  = prefixes(
		"::/128", "::1/128", "100::/64", "100:0:0:1::/64", "64:ff9b:1::/48",
		"2001:2::/48", "2001:db8::/32", "3fff::/20", "5f00::/16",
		"fd00:ec2::254/128", "fe80::/10", "ff00::/8",
	)
	v6PrivatePrefixes = prefixes("fc00::/7", "fec0::/10")
	v4MappedPrefix    = netip.MustParsePrefix("::ffff:0:0/96")
	nat64Prefix       = netip.MustParsePrefix("64:ff9b::/96")
	sixToFourPrefix   = netip.MustParsePrefix("2002::/16")
	teredoPrefix      = netip.MustParsePrefix("2001:0::/32")
)

func prefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, cidr := range cidrs {
		out = append(out, netip.MustParsePrefix(cidr))
	}

	return out
}

func inPrefixes(addr netip.Addr, list []netip.Prefix) bool {
	for _, prefix := range list {
		if prefix.Contains(addr) {
			return true
		}
	}

	return false
}

func v4Reserved(addr netip.Addr) bool { return inPrefixes(addr, v4ReservedPrefixes) }

func v4VPNMapped(addr netip.Addr) bool { return inPrefixes(addr, v4VPNMappedPrefixes) }

func v4Private(addr netip.Addr) bool { return inPrefixes(addr, v4PrivatePrefixes) }

func v6Reserved(addr netip.Addr) bool { return inPrefixes(addr, v6ReservedPrefixes) }

func v6Private(addr netip.Addr) bool { return inPrefixes(addr, v6PrivatePrefixes) }

func embeddedIPv4(bytes [16]byte) ([4]byte, bool) {
	var out [4]byte
	addr := netip.AddrFrom16(bytes)
	switch {
	case v4MappedPrefix.Contains(addr), nat64Prefix.Contains(addr):
		copy(out[:], bytes[12:16])
		return out, true
	case sixToFourPrefix.Contains(addr):
		copy(out[:], bytes[2:6])
		return out, true
	}

	return out, false
}

func teredoClass(bytes [16]byte) (IPClass, bool) {
	addr := netip.AddrFrom16(bytes)
	if !teredoPrefix.Contains(addr) {
		return "", false
	}
	var server, client [4]byte
	copy(server[:], bytes[4:8])
	for i := range 4 {
		client[i] = bytes[12+i] ^ 0xff
	}

	return stricterClass(classifyV4(server), classifyV4(client)), true
}

func stricterClass(left, right IPClass) IPClass {
	rank := map[IPClass]int{IPPublic: 0, IPPrivate: 1, IPVPNMapped: 2, IPAlwaysBlocked: 3}
	if rank[left] >= rank[right] {
		return left
	}

	return right
}
