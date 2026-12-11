package importer

import "net"

// Names of the interface attributes a hardware address goes into.
const (
	MACAddressAttr      = "mac-address"
	HardwareAddressAttr = "hardware-address"
)

// HardwareAddressAttrFor returns the interface attribute that holds hw:
// MACAddressAttr for a 6-byte MAC address and HardwareAddressAttr for any
// other length, such as an 8-byte FireWire or a 20-byte InfiniBand address
// (NETMAP-R125). Only 6-byte addresses are MAC addresses (NETMAP-R73), so
// an interface with another address is imported without a MAC address
// instead of making the whole import fail.
func HardwareAddressAttrFor(hw net.HardwareAddr) string {
	if len(hw) == 6 {
		return MACAddressAttr
	}
	return HardwareAddressAttr
}
