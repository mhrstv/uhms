package checker

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var errBlocked = errors.New("target address is not allowed")

var specialNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

func allowedAddress(ip netip.Addr, allowPrivate bool) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() {
		return allowPrivate
	}
	if !ip.IsGlobalUnicast() || ip.Zone() != "" {
		return false
	}
	for _, prefix := range specialNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func targetDialer(privateTargets []string) (func(context.Context, string, string) (net.Conn, error), error) {
	allowed := make(map[string]bool)
	for _, target := range privateTargets {
		target = strings.ToLower(strings.TrimSpace(target))
		if target == "" {
			continue
		}
		host, port, err := net.SplitHostPort(target)
		n, portErr := strconv.ParseUint(port, 10, 16)
		if err != nil || host == "" || portErr != nil || n == 0 {
			return nil, errors.New("UHMS_CHECKER_PRIVATE_TARGETS requires comma-separated host:port entries")
		}
		allowed[target] = true
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		allowPrivate := allowed[strings.ToLower(address)]
		dialer := net.Dialer{
			Timeout: 30 * time.Second,
			ControlContext: func(_ context.Context, _, addr string, _ syscall.RawConn) error {
				peer, err := netip.ParseAddrPort(addr)
				if err != nil || !allowedAddress(peer.Addr(), allowPrivate) {
					return errBlocked
				}
				return nil
			},
		}
		return dialer.DialContext(ctx, network, address)
	}, nil
}
