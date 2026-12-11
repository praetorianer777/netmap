package types

import (
	"bytes"
	"net"
	"net/netip"
	"strconv"
)

// Equal reports whether a and b denote the same value of type v. Integers
// compare by number, so "0100" equals "100" and "+5" equals "5". IP
// addresses and prefixes compare in the canonical form of net/netip:
// "2001:0db8::0001" equals "2001:db8::1", but an IPv4-mapped IPv6 address
// differs from its IPv4 address, zones compare exactly, and a prefix keeps
// its host bits, so "10.0.0.1/24" differs from "10.0.0.0/24". MAC
// addresses compare by their bytes, ignoring case and separators: colons,
// hyphens, dots or none, as net.ParseMAC accepts them. Strings, Booleans and values of a v that is not
// Valid compare as exact strings; so does any pair in which a or b is not
// a valid value of v.
func (v ValueType) Equal(a, b string) bool {
	if a == b {
		return true
	}
	switch v {
	case Integer:
		x, errA := strconv.ParseInt(a, 10, 64)
		y, errB := strconv.ParseInt(b, 10, 64)
		return errA == nil && errB == nil && x == y
	case IPAddress:
		x, errA := netip.ParseAddr(a)
		y, errB := netip.ParseAddr(b)
		return errA == nil && errB == nil && x == y
	case IPPrefix:
		x, errA := netip.ParsePrefix(a)
		y, errB := netip.ParsePrefix(b)
		return errA == nil && errB == nil && x == y
	case MACAddress:
		x, errA := net.ParseMAC(a)
		y, errB := net.ParseMAC(b)
		return errA == nil && errB == nil && bytes.Equal(x, y)
	}
	return false
}
