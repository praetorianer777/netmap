package types

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
)

// ValueType says what the value of an attribute looks like. Its value is
// the spelling used under the key "type" in a definition file.
type ValueType string

// The value types an attribute may declare.
const (
	String     ValueType = "string"
	Integer    ValueType = "integer"
	Boolean    ValueType = "boolean"
	IPAddress  ValueType = "ip-address"
	IPPrefix   ValueType = "ip-prefix"
	MACAddress ValueType = "mac-address"
)

// ErrInvalidValue reports a value that does not fit its value type.
var ErrInvalidValue = errors.New("invalid value")

// ParseValueType returns the value type spelled s. An empty s means
// String, so that a definition may leave the type out. Any other unknown
// spelling wraps ErrUnknownValueType.
func ParseValueType(s string) (ValueType, error) {
	if s == "" {
		return String, nil
	}
	v := ValueType(s)
	if !v.Valid() {
		return "", fmt.Errorf("%w: %q", ErrUnknownValueType, s)
	}
	return v, nil
}

// Valid reports whether v is one of the defined value types.
func (v ValueType) Valid() bool {
	switch v {
	case String, Integer, Boolean, IPAddress, IPPrefix, MACAddress:
		return true
	}
	return false
}

// Check reports whether s is a valid value of type v and wraps
// ErrInvalidValue if not. Every string is a valid String. An Integer is a
// base-10 number with an optional sign that fits in 64 bits. A Boolean is
// "true" or "false". An IPAddress is what netip.ParseAddr accepts, without
// an IPv6 zone such as "%eth0". An IPPrefix is what netip.ParsePrefix
// accepts, without host bits set: 192.0.2.0/24, not 192.0.2.1/24. A
// MACAddress is a 6-byte address in a form net.ParseMAC accepts. For a v
// that is not Valid, Check wraps ErrUnknownValueType.
func (v ValueType) Check(s string) error {
	var err error
	switch v {
	case String:
		return nil
	case Integer:
		_, err = strconv.ParseInt(s, 10, 64)
	case Boolean:
		if s != "true" && s != "false" {
			err = errors.New(`want "true" or "false"`)
		}
	case IPAddress:
		var a netip.Addr
		if a, err = netip.ParseAddr(s); err == nil && a.Zone() != "" {
			err = fmt.Errorf("zone %q not allowed", a.Zone())
		}
	case IPPrefix:
		var p netip.Prefix
		if p, err = netip.ParsePrefix(s); err == nil && p != p.Masked() {
			err = fmt.Errorf("host bits set, want %s", p.Masked())
		}
	case MACAddress:
		var hw net.HardwareAddr
		if hw, err = net.ParseMAC(s); err == nil && len(hw) != 6 {
			err = fmt.Errorf("%d bytes, want 6", len(hw))
		}
	default:
		return fmt.Errorf("%w: %q", ErrUnknownValueType, string(v))
	}
	if err != nil {
		return fmt.Errorf("%w: %q is not a valid %s: %v", ErrInvalidValue, s, v, err)
	}
	return nil
}
