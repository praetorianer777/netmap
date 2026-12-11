package types

import "testing"

func TestEqualComparesInvalidValuesExactly(t *testing.T) {
	for _, tc := range []struct {
		v    ValueType
		a, b string
		want bool
	}{
		{Integer, "ten", "ten", true},
		{Integer, "ten", "10", false},
		{Integer, "99999999999999999999", "099999999999999999999", false},
		{IPAddress, "192.0.2.01", "192.0.2.1", false},
		{IPAddress, "host", "host", true},
		{IPPrefix, "10.0.0.0", "10.0.0.0/32", false},
		{MACAddress, "001A2B3C4D5E", "00:1a:2b:3c:4d:5e", true},
		{MACAddress, "00:1a:2b:3c:4d:zz", "00:1A:2B:3C:4D:ZZ", false},
		{Boolean, "TRUE", "true", false},
		{ValueType("speed"), "100G", "100G", true},
		{ValueType("speed"), "100G", "100g", false},
	} {
		if got := tc.v.Equal(tc.a, tc.b); got != tc.want {
			t.Errorf("%s.Equal(%q, %q) = %v, want %v", tc.v, tc.a, tc.b, got, tc.want)
		}
	}
}
