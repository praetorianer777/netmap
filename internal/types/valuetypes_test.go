package types

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestAttributeValueTypesAndRequired(t *testing.T) {
	req.Verifies(t, "NETMAP-R48")

	t.Run("all value types and required flag", func(t *testing.T) {
		r, err := Load(fstest.MapFS{"x.yaml": {Data: []byte(`
types:
  - name: sw
    kind: node
    layer: l2
    attributes:
      - {name: serial, type: string, required: true}
      - {name: ports, type: integer}
      - {name: managed, type: boolean, required: false}
      - {name: mgmt-ip, type: ip-address}
      - {name: mgmt-net, type: ip-prefix}
      - {name: base-mac, type: mac-address}
      - {name: site}
    identity: [serial]
`)}})
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		got, ok := r.NodeType("sw")
		if !ok {
			t.Fatal("NodeType(sw) not found")
		}
		want := []Attribute{
			{Name: "serial", Type: String, Required: true},
			{Name: "ports", Type: Integer},
			{Name: "managed", Type: Boolean},
			{Name: "mgmt-ip", Type: IPAddress},
			{Name: "mgmt-net", Type: IPPrefix},
			{Name: "base-mac", Type: MACAddress},
			{Name: "site", Type: String},
		}
		if !reflect.DeepEqual(got.Attributes, want) {
			t.Fatalf("Attributes = %+v\nwant %+v", got.Attributes, want)
		}
	})
	for _, bad := range []string{"str", "String", "int", "ipv4", "mac"} {
		t.Run("unknown value type "+bad, func(t *testing.T) {
			err := loadErr(t, map[string]string{"x.yaml": `
types:
  - name: sw
    kind: node
    layer: l2
    attributes: [{name: serial}, {name: mgmt-ip, type: ` + bad + `}]
    identity: [serial]
`})
			wantErr(t, err, ErrUnknownValueType, "x.yaml", `"sw"`, `"mgmt-ip"`, `"`+bad+`"`)
		})
	}
	t.Run("required not a boolean", func(t *testing.T) {
		err := loadErr(t, map[string]string{"x.yaml": `
types:
  - name: sw
    kind: node
    layer: l2
    attributes: [{name: serial, required: maybe}]
    identity: [serial]
`})
		for _, m := range []string{"x.yaml", "maybe"} {
			if !strings.Contains(err.Error(), m) {
				t.Errorf("error %q does not mention %q", err, m)
			}
		}
	})
}

func TestValueTypeCheck(t *testing.T) {
	cases := []struct {
		v    ValueType
		good []string
		bad  []string
	}{
		{String, []string{"", "anything"}, nil},
		{Integer, []string{"0", "42", "-7", "+3", "9223372036854775807"}, []string{"", "1.5", "0x10", "1_000", "9223372036854775808", "ten"}},
		{Boolean, []string{"true", "false"}, []string{"", "True", "yes", "1"}},
		{IPAddress, []string{"192.0.2.1", "2001:db8::1"}, []string{"", "192.0.2.256", "192.0.2.0/24", "host"}},
		{IPPrefix, []string{"192.0.2.0/24", "2001:db8::/32"}, []string{"", "192.0.2.1", "192.0.2.0/33"}},
		{MACAddress, []string{"00:1a:2b:3c:4d:5e", "00-1A-2B-3C-4D-5E", "001a.2b3c.4d5e"}, []string{"", "00:1a:2b:3c:4d", "zz:1a:2b:3c:4d:5e"}},
	}
	for _, c := range cases {
		for _, s := range c.good {
			if err := c.v.Check(s); err != nil {
				t.Errorf("%s.Check(%q) = %v, want nil", c.v, s, err)
			}
		}
		for _, s := range c.bad {
			if err := c.v.Check(s); !errors.Is(err, ErrInvalidValue) {
				t.Errorf("%s.Check(%q) = %v, want ErrInvalidValue", c.v, s, err)
			}
		}
	}
	if err := ValueType("ipv4").Check("192.0.2.1"); !errors.Is(err, ErrUnknownValueType) {
		t.Errorf("Check on unknown type = %v, want ErrUnknownValueType", err)
	}
}

func TestStrictAddressValueFormats(t *testing.T) {
	req.Verifies(t, "NETMAP-R73")

	cases := []struct {
		v    ValueType
		good []string
		bad  []string
	}{
		{MACAddress,
			[]string{"00:1a:2b:3c:4d:5e", "00-1A-2B-3C-4D-5E", "001a.2b3c.4d5e"},
			[]string{"02:00:5e:10:00:00:00:01", "0000.5e10.0000.0001", "00:00:00:00:fe:80:00:00:00:00:00:00:02:00:5e:10:00:00:00:01"}},
		{IPPrefix,
			[]string{"192.0.2.0/24", "192.0.2.1/32", "0.0.0.0/0", "2001:db8::/32", "2001:db8::1/128"},
			[]string{"192.0.2.1/24", "10.0.0.128/24", "2001:db8::1/64", "2001:db8:1::/32"}},
		{IPAddress,
			[]string{"192.0.2.1", "fe80::1", "2001:db8::1"},
			[]string{"fe80::1%eth0", "fe80::1%2", "2001:db8::1%eth0"}},
	}
	for _, c := range cases {
		for _, s := range c.good {
			if err := c.v.Check(s); err != nil {
				t.Errorf("%s.Check(%q) = %v, want nil", c.v, s, err)
			}
		}
		for _, s := range c.bad {
			if err := c.v.Check(s); !errors.Is(err, ErrInvalidValue) {
				t.Errorf("%s.Check(%q) = %v, want ErrInvalidValue", c.v, s, err)
			}
		}
	}

	r, err := Load(fstest.MapFS{"x.yaml": {Data: []byte(`
types:
  - name: interface
    kind: node
    layer: physical
    identity: [name]
    attributes:
      - {name: name, required: true}
      - {name: mac, type: mac-address}
      - {name: address, type: ip-address}
      - {name: network, type: ip-prefix}
`)}})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(r)
	if err := g.AddNode(graph.Node{ID: "eth0", Type: "interface", Layer: graph.Physical},
		graph.AttrValue{Name: "name", State: graph.Observed, Value: "eth0", Source: "collector:snmp"}); err != nil {
		t.Fatal(err)
	}
	for _, a := range [][2]string{{"mac", "02:00:5e:10:00:00:00:01"}, {"address", "fe80::1%eth0"}, {"network", "192.0.2.1/24"}} {
		if err := g.SetAttr("eth0", graph.Observed, a[0], a[1], "collector:snmp"); !errors.Is(err, graph.ErrInvalidValue) {
			t.Errorf("SetAttr(%s, %q) = %v, want graph.ErrInvalidValue", a[0], a[1], err)
		}
	}
}
