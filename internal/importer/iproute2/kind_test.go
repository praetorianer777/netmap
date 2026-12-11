package iproute2

import (
	"os"
	"testing"
)

func TestKindTellsLinkFromAddr(t *testing.T) {
	for in, want := range map[string]string{
		`[{"ifindex":1,"ifname":"eth0","addr_info":[{"family":"inet","local":"10.0.0.1","prefixlen":24}]},{}]`: InputAddr4,
		`[{"ifindex":1,"ifname":"eth0","addr_info":[{"family":"inet6","local":"fe80::1","prefixlen":64}]},{}]`: InputAddr6,
		`[{"ifindex":1,"ifname":"lo","addr_info":[]}]`:                                                         InputAddr,
	} {
		if got := (Importer{}).Kind([]byte(in)); got != want {
			t.Errorf("Kind(%s) = %q, want %q", in, got, want)
		}
	}
	for file, want := range map[string]string{"testdata/web01-link.json": InputLink, "testdata/web01-addr.json": InputAddr} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := (Importer{}).Kind(b); got != want {
			t.Errorf("Kind(%s) = %q, want %q", file, got, want)
		}
	}
}
