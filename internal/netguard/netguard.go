// Package netguard keeps the requests Tracelet makes on users' behalf, such as webhooks and
// uptime checks, off private networks, so whoever sets one up cannot reach internal services.
package netguard

import (
	"net"
	"net/netip"
	"syscall"
)

var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

// IsPublic reports whether ip is on the public internet.
func IsPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !sharedAddressSpace.Contains(ip)
}

// Control is a net.Dialer Control that refuses addresses that are not public with blocked.
// It checks the address as it is dialled, after DNS and on every redirect, so a name that
// resolves to a private address is refused too. A proxy would hide the real address, so a
// client using it must not use one.
func Control(blocked error) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || !IsPublic(ip) {
			return blocked
		}
		return nil
	}
}
