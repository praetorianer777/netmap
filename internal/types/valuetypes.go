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
// "true" or "false". An IPAddress, IPPrefix or MACAddress is what
// netip.ParseAddr, netip.ParsePrefix or net.ParseMAC accept. For a v that
// is not Valid, Check wraps ErrUnknownValueType.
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
		_, err = netip.ParseAddr(s)
	case IPPrefix:
		_, err = netip.ParsePrefix(s)
	case MACAddress:
		_, err = net.ParseMAC(s)
	default:
		return fmt.Errorf("%w: %q", ErrUnknownValueType, string(v))
	}
	if err != nil {
		return fmt.Errorf("%w: %q is not a valid %s: %v", ErrInvalidValue, s, v, err)
	}
	return nil
}
