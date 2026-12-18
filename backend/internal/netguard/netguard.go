// Package netguard blocks outbound network requests to loopback, private,
// link-local and reserved IP ranges. Tailscale CGNAT (100.64.0.0/10) is
// intentionally allowed so private Tailscale-hosted instances keep working.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"
)

// ErrBlockedAddress is returned when a destination resolves to an address
// that must not be contacted.
var ErrBlockedAddress = errors.New("destination address is not allowed")

var blockedPrefixes = []netip.Prefix{
	// IPv4 special-purpose ranges.
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network" / unspecified
	netip.MustParsePrefix("10.0.0.0/8"),      // RFC1918
	netip.MustParsePrefix("127.0.0.0/8"),     // loopback
	netip.MustParsePrefix("169.254.0.0/16"),  // link-local, cloud metadata
	netip.MustParsePrefix("172.16.0.0/12"),   // RFC1918
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("192.168.0.0/16"),  // RFC1918
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("224.0.0.0/4"),     // multicast
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved and broadcast
	// IPv6 special-purpose ranges.
	netip.MustParsePrefix("::/96"),         // IPv4-compatible / unspecified
	netip.MustParsePrefix("100::/64"),      // discard-only
	netip.MustParsePrefix("2001:2::/48"),   // benchmarking
	netip.MustParsePrefix("2001:10::/28"),  // ORCHID
	netip.MustParsePrefix("2001:20::/28"),  // ORCHIDv2
	netip.MustParsePrefix("2001:db8::/32"), // documentation
	netip.MustParsePrefix("fc00::/7"),      // unique local
	netip.MustParsePrefix("fe80::/10"),     // link-local
	netip.MustParsePrefix("ff00::/8"),      // multicast
}

// LookupIPFunc resolves a hostname into IP addresses.
type LookupIPFunc func(ctx context.Context, host string) ([]netip.Addr, error)

// DefaultLookupIP resolves hostnames using the system resolver.
func DefaultLookupIP(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// IsBlockedAddr reports whether addr is loopback, private, link-local,
// multicast, reserved or otherwise unsafe to contact. 100.64.0.0/10 is not
// blocked.
func IsBlockedAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	if addr.IsUnspecified() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() {
		return true
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ValidateHost checks that host is either a public IP literal or a hostname
// whose every resolved address is allowed.
func ValidateHost(ctx context.Context, lookup LookupIPFunc, host string) error {
	host = normalizeHost(host)
	if host == "" {
		return errors.New("host is required")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if IsBlockedAddr(addr) {
			return ErrBlockedAddress
		}
		return nil
	}
	if lookup == nil {
		lookup = DefaultLookupIP
	}
	addrs, err := lookup(ctx, host)
	if err != nil {
		return fmt.Errorf("resolve host %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("host %q resolved to no addresses", host)
	}
	for _, addr := range addrs {
		if IsBlockedAddr(addr) {
			return ErrBlockedAddress
		}
	}
	return nil
}

// DialContext returns a net.Dialer-compatible dial function that resolves
// each host, rejects blocked addresses and dials the checked IP directly so a
// DNS rebinding answer cannot swap in a private address between check and dial.
func DialContext(lookup LookupIPFunc) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if lookup == nil {
		lookup = DefaultLookupIP
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("netguard: %w", err)
		}
		host = normalizeHost(host)

		var addrs []netip.Addr
		if parsed, parseErr := netip.ParseAddr(host); parseErr == nil {
			addrs = []netip.Addr{parsed}
		} else {
			resolved, lookupErr := lookup(ctx, host)
			if lookupErr != nil {
				return nil, fmt.Errorf("netguard: resolve host %q: %w", host, lookupErr)
			}
			addrs = resolved
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("netguard: host %q resolved to no addresses", host)
		}
		for _, candidate := range addrs {
			if IsBlockedAddr(candidate) {
				return nil, ErrBlockedAddress
			}
		}

		var lastErr error
		for _, candidate := range addrs {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(candidate.Unmap().String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
			if ctx.Err() != nil {
				break
			}
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, ErrBlockedAddress
	}
}

func normalizeHost(host string) string {
	host = strings.TrimSpace(host)
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	return host
}
