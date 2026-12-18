package netguard

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func TestIsBlockedAddr(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"127.255.255.254",
		"10.0.0.1",
		"172.16.0.1",
		"172.31.255.254",
		"192.168.1.1",
		"169.254.169.254",
		"0.0.0.0",
		"0.1.2.3",
		"224.0.0.1",
		"240.0.0.1",
		"255.255.255.255",
		"::",
		"::1",
		"fe80::1",
		"fc00::1",
		"fd12::1",
		"ff02::1",
		"::ffff:127.0.0.1",
		"::ffff:169.254.169.254",
		"192.0.2.10",
		"198.51.100.7",
		"203.0.113.9",
		"198.18.0.1",
	}
	for _, raw := range blocked {
		addr := netip.MustParseAddr(raw)
		if !IsBlockedAddr(addr) {
			t.Errorf("IsBlockedAddr(%s) = false, want true", raw)
		}
	}

	allowed := []string{
		"100.79.24.69", // Tailscale CGNAT (demo instance)
		"100.64.0.1",
		"100.127.255.254",
		"8.8.8.8",
		"1.1.1.1",
		"93.184.216.34",
		"2606:4700:4700::1111",
		"::ffff:100.79.24.69",
	}
	for _, raw := range allowed {
		addr := netip.MustParseAddr(raw)
		if IsBlockedAddr(addr) {
			t.Errorf("IsBlockedAddr(%s) = true, want false", raw)
		}
	}
}

func TestValidateHostUsesLookupAndChecksAllAddresses(t *testing.T) {
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "public.test":
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		case "tailscale.test":
			return []netip.Addr{netip.MustParseAddr("100.79.24.69")}, nil
		case "internal.test":
			return []netip.Addr{netip.MustParseAddr("10.0.0.8")}, nil
		case "mixed.test":
			return []netip.Addr{
				netip.MustParseAddr("93.184.216.34"),
				netip.MustParseAddr("169.254.169.254"),
			}, nil
		default:
			return nil, errors.New("no such host")
		}
	}
	ctx := context.Background()

	for _, host := range []string{"93.184.216.34", "100.79.24.69", "public.test", "tailscale.test"} {
		if err := ValidateHost(ctx, lookup, host); err != nil {
			t.Errorf("ValidateHost(%q) error = %v, want nil", host, err)
		}
	}
	for _, host := range []string{
		"127.0.0.1", "10.1.2.3", "192.168.0.5", "169.254.169.254",
		"::1", "fe80::1", "internal.test", "mixed.test",
	} {
		if err := ValidateHost(ctx, lookup, host); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("ValidateHost(%q) error = %v, want ErrBlockedAddress", host, err)
		}
	}
}

func TestDialContextBlocksPrivateDestinations(t *testing.T) {
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "internal.test" {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
	}
	dial := DialContext(lookup)
	ctx := context.Background()

	for _, addr := range []string{"127.0.0.1:80", "internal.test:80", "[::1]:8080", "169.254.169.254:80"} {
		_, err := dial(ctx, "tcp", addr)
		if !errors.Is(err, ErrBlockedAddress) {
			t.Fatalf("DialContext(%q) error = %v, want ErrBlockedAddress", addr, err)
		}
		if strings.Contains(err.Error(), "127.0.0.1") && addr == "internal.test:80" {
			t.Fatalf("DialContext error leaked resolved address: %v", err)
		}
	}
}
