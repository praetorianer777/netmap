// Package snmptest runs simulated SNMP agents with LLDP-MIB tables in the
// test process, for tests of SNMP discovery.
package snmptest

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gosnmp/gosnmp"
)

// Agent is a simulated SNMP agent: it answers Get, GetNext and GetBulk over
// UDP from a fixed table of variables, as v2c with a community and as v3
// with one USM user (SHA authentication, AES privacy) including engine
// discovery. A silent agent reads requests and never answers, as an agent
// behind a firewall that drops them.
type Agent struct {
	conn      *net.UDPConn
	community string
	user      string
	authPass  string
	privPass  string
	engineID  string
	// authKey and privKey are the USM keys localized to engineID. Start
	// derives them before the agent serves: deriving a key hashes a
	// mebibyte, and doing that inside the first request made that request
	// outlast short client timeouts on a busy machine under -race.
	authKey []byte
	privKey []byte
	// Requests counts the messages the agent received.
	Requests atomic.Int64
	done     chan struct{}

	mu     sync.Mutex
	silent bool
	vars   []gosnmp.SnmpPDU
	errs   []error
}

// Credentials every agent accepts: the v2c community and the v3 user with its
// authentication and privacy passphrases.
const (
	Community = "lab-ro"
	V3User    = "netmap"
	V3Auth    = "auth-passphrase"
	V3Priv    = "priv-passphrase"
)

// Start binds one agent per loopback address, all on one UDP port,
// because an LLDP management address carries no port and discovery uses one
// port for every device. Linux routes all of 127.0.0.0/8 to loopback. The
// agents stop when t ends, and their errors fail t.
func Start(t *testing.T, addrs []string) (uint16, []*Agent) {
	t.Helper()
	port, agents, err := Serve(addrs)
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range agents {
		t.Cleanup(func() {
			for _, err := range a.Close() {
				t.Errorf("agent %s: %v", addrs[i], err)
			}
		})
	}
	return port, agents
}

// Serve is Start for programs outside tests: it binds one agent per
// address, all on one UDP port, and leaves stopping them to the caller.
func Serve(addrs []string) (uint16, []*Agent, error) {
	for range 20 {
		first, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(addrs[0])})
		if err != nil {
			return 0, nil, fmt.Errorf("listen on %s: %w", addrs[0], err)
		}
		port := first.LocalAddr().(*net.UDPAddr).Port
		conns := []*net.UDPConn{first}
		for _, a := range addrs[1:] {
			c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(a), Port: port})
			if err != nil {
				break
			}
			conns = append(conns, c)
		}
		if len(conns) < len(addrs) {
			for _, c := range conns {
				c.Close()
			}
			continue
		}
		agents := make([]*Agent, len(conns))
		for i, c := range conns {
			a := &Agent{
				conn:      c,
				community: Community,
				user:      V3User,
				authPass:  V3Auth,
				privPass:  V3Priv,
				engineID:  fmt.Sprintf("\x80\x00\x1f\x88\x04sim%d", i),
				done:      make(chan struct{}),
			}
			keys := a.usmWithoutKeys()
			if err := keys.InitSecurityKeys(); err != nil {
				for _, c := range conns {
					c.Close()
				}
				for _, started := range agents[:i] {
					<-started.done
				}
				return 0, nil, fmt.Errorf("derive USM keys: %w", err)
			}
			a.authKey, a.privKey = keys.SecretKey, keys.PrivacyKey
			agents[i] = a
			go a.serve()
		}
		return uint16(port), agents, nil
	}
	return 0, nil, fmt.Errorf("no UDP port free on all of %v", addrs)
}

// Close stops the agent and returns the errors it met while serving.
func (a *Agent) Close() []error {
	a.conn.Close()
	<-a.done
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.errs)
}

// Set replaces the variables the agent serves.
func (a *Agent) Set(vars []gosnmp.SnmpPDU) {
	slices.SortFunc(vars, func(x, y gosnmp.SnmpPDU) int { return compareOID(x.Name, y.Name) })
	a.mu.Lock()
	a.vars = vars
	a.mu.Unlock()
}

// Silence makes the agent drop every further request unanswered.
func (a *Agent) Silence() {
	a.mu.Lock()
	a.silent = true
	a.mu.Unlock()
}

func (a *Agent) fail(err error) {
	a.mu.Lock()
	a.errs = append(a.errs, err)
	a.mu.Unlock()
}

func (a *Agent) serve() {
	defer close(a.done)
	buf := make([]byte, 65535)
	for {
		n, from, err := a.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		a.Requests.Add(1)
		a.mu.Lock()
		silent := a.silent
		a.mu.Unlock()
		if silent {
			continue
		}
		out, err := a.handle(slices.Clone(buf[:n]))
		if err != nil {
			a.fail(err)
			continue
		}
		if out != nil {
			if _, err := a.conn.WriteToUDP(out, from); err != nil {
				a.fail(err)
			}
		}
	}
}

func (a *Agent) handle(msg []byte) ([]byte, error) {
	version, err := messageVersion(msg)
	if err != nil {
		return nil, err
	}
	if version != gosnmp.Version3 {
		dec := &gosnmp.GoSNMP{Version: version, Community: a.community}
		req, err := dec.SnmpDecodePacket(msg)
		if err != nil {
			return nil, err
		}
		if req.Community != a.community {
			return nil, nil
		}
		return (&gosnmp.SnmpPacket{
			Version:   version,
			Community: a.community,
			PDUType:   gosnmp.GetResponse,
			RequestID: req.RequestID,
			Variables: a.answer(req),
		}).MarshalMsg()
	}

	dec := &gosnmp.GoSNMP{
		Version:            gosnmp.Version3,
		SecurityModel:      gosnmp.UserSecurityModel,
		MsgFlags:           gosnmp.AuthPriv,
		SecurityParameters: a.usm(),
	}
	req, err := dec.SnmpDecodePacket(msg)
	if err != nil {
		// A request under other keys decrypts to garbage; an agent drops it.
		return nil, nil
	}
	sp := req.SecurityParameters.(*gosnmp.UsmSecurityParameters)
	if sp.AuthoritativeEngineID == "" {
		return (&gosnmp.SnmpPacket{
			Version:       gosnmp.Version3,
			MsgFlags:      gosnmp.NoAuthNoPriv,
			SecurityModel: gosnmp.UserSecurityModel,
			SecurityParameters: &gosnmp.UsmSecurityParameters{
				AuthoritativeEngineID:    a.engineID,
				AuthoritativeEngineBoots: 1,
				AuthoritativeEngineTime:  100,
			},
			PDUType:         gosnmp.Report,
			MsgID:           req.MsgID,
			RequestID:       req.RequestID,
			ContextEngineID: a.engineID,
			Variables: []gosnmp.SnmpPDU{
				{Name: ".1.3.6.1.6.3.15.1.1.4.0", Type: gosnmp.Counter32, Value: uint32(1)},
			},
		}).MarshalMsg()
	}
	if sp.UserName != a.user || req.MsgFlags&gosnmp.AuthPriv != gosnmp.AuthPriv {
		return nil, nil
	}
	reply := a.usm()
	reply.AuthoritativeEngineBoots = 1
	reply.AuthoritativeEngineTime = 100
	reply.PrivacyParameters = []byte(fmt.Sprintf("salt%04d", a.Requests.Load()%10000))
	return (&gosnmp.SnmpPacket{
		Version:            gosnmp.Version3,
		MsgFlags:           gosnmp.AuthPriv,
		SecurityModel:      gosnmp.UserSecurityModel,
		SecurityParameters: reply,
		PDUType:            gosnmp.GetResponse,
		MsgID:              req.MsgID,
		RequestID:          req.RequestID,
		ContextEngineID:    a.engineID,
		Variables:          a.answer(req),
	}).MarshalMsg()
}

func (a *Agent) usm() *gosnmp.UsmSecurityParameters {
	u := a.usmWithoutKeys()
	u.SecretKey, u.PrivacyKey = a.authKey, a.privKey
	return u
}

func (a *Agent) usmWithoutKeys() *gosnmp.UsmSecurityParameters {
	return &gosnmp.UsmSecurityParameters{
		AuthoritativeEngineID:    a.engineID,
		UserName:                 a.user,
		AuthenticationProtocol:   gosnmp.SHA,
		AuthenticationPassphrase: a.authPass,
		PrivacyProtocol:          gosnmp.AES,
		PrivacyPassphrase:        a.privPass,
	}
}

// messageVersion reads the version that opens every SNMP message:
// SEQUENCE { INTEGER version, ... }.
func messageVersion(msg []byte) (gosnmp.SnmpVersion, error) {
	if len(msg) < 2 || msg[0] != 0x30 {
		return 0, errors.New("message is not a SEQUENCE")
	}
	i := 2
	if msg[1]&0x80 != 0 {
		i += int(msg[1] & 0x7f)
	}
	if len(msg) < i+3 || msg[i] != 0x02 || msg[i+1] != 1 {
		return 0, errors.New("message does not start with a version")
	}
	return gosnmp.SnmpVersion(msg[i+2]), nil
}

func (a *Agent) answer(req *gosnmp.SnmpPacket) []gosnmp.SnmpPDU {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []gosnmp.SnmpPDU
	switch req.PDUType {
	case gosnmp.GetRequest:
		for _, v := range req.Variables {
			out = append(out, a.get(v.Name))
		}
	case gosnmp.GetNextRequest:
		for _, v := range req.Variables {
			out = append(out, a.next(v.Name))
		}
	case gosnmp.GetBulkRequest:
		nonRep := min(int(req.NonRepeaters), len(req.Variables))
		for _, v := range req.Variables[:nonRep] {
			out = append(out, a.next(v.Name))
		}
		cur := make([]string, 0, len(req.Variables)-nonRep)
		for _, v := range req.Variables[nonRep:] {
			cur = append(cur, v.Name)
		}
		for range req.MaxRepetitions {
			for i, name := range cur {
				v := a.next(name)
				out = append(out, v)
				cur[i] = v.Name
			}
		}
	}
	return out
}

func (a *Agent) get(name string) gosnmp.SnmpPDU {
	for _, v := range a.vars {
		if compareOID(v.Name, name) == 0 {
			return v
		}
	}
	return gosnmp.SnmpPDU{Name: name, Type: gosnmp.NoSuchObject}
}

func (a *Agent) next(name string) gosnmp.SnmpPDU {
	for _, v := range a.vars {
		if compareOID(v.Name, name) > 0 {
			return v
		}
	}
	return gosnmp.SnmpPDU{Name: name, Type: gosnmp.EndOfMibView}
}

func compareOID(x, y string) int {
	xs := strings.Split(strings.TrimPrefix(x, "."), ".")
	ys := strings.Split(strings.TrimPrefix(y, "."), ".")
	for i := range min(len(xs), len(ys)) {
		a, _ := strconv.Atoi(xs[i])
		b, _ := strconv.Atoi(ys[i])
		if a != b {
			return a - b
		}
	}
	return len(xs) - len(ys)
}

// MIB builds the variables of a simulated LLDP device.
type MIB struct {
	Vars []gosnmp.SnmpPDU
}

const lldp = ".1.0.8802.1.1.2.1"

// Capability octets of LldpSystemCapabilitiesMap.
const (
	CapRouter  = 0x08
	CapBridge  = 0x20
	CapStation = 0x01
)

func (m *MIB) octets(oid string, v []byte) {
	m.Vars = append(m.Vars, gosnmp.SnmpPDU{Name: oid, Type: gosnmp.OctetString, Value: v})
}

func (m *MIB) integer(oid string, v int) {
	m.Vars = append(m.Vars, gosnmp.SnmpPDU{Name: oid, Type: gosnmp.Integer, Value: v})
}

// Local sets the device's sysName, its chassis ID, a MAC address, and its
// enabled capabilities.
func (m *MIB) Local(sysName string, chassisMAC string, caps byte) {
	mac, _ := net.ParseMAC(chassisMAC)
	m.octets(".1.3.6.1.2.1.1.5.0", []byte(sysName))
	m.integer(lldp+".3.1.0", 4)
	m.octets(lldp+".3.2.0", mac)
	m.octets(lldp+".3.3.0", []byte(sysName))
	m.octets(lldp+".3.6.0", []byte{caps, 0})
}

// Port adds local port num, named by ifName with description desc.
func (m *MIB) Port(num int, ifName, desc string) {
	m.integer(fmt.Sprintf("%s.3.7.1.2.%d", lldp, num), 5)
	m.octets(fmt.Sprintf("%s.3.7.1.3.%d", lldp, num), []byte(ifName))
	m.octets(fmt.Sprintf("%s.3.7.1.4.%d", lldp, num), []byte(desc))
}

// Remote is one row of the LLDP neighbour table: the neighbour's chassis and
// port IDs with their subtypes, its system name, enabled capabilities and,
// unless empty, its IPv4 management address.
type Remote struct {
	ChassisSubtype int
	Chassis        []byte
	PortSubtype    int
	Port           []byte
	PortDesc       string
	SysName        string
	Caps           byte
	Mgmt           string
}

// MACBytes parses a MAC address into its octets.
func MACBytes(s string) []byte {
	mac, _ := net.ParseMAC(s)
	return mac
}

// Remote adds the neighbour r, seen on localPort, to the neighbour table.
func (m *MIB) Remote(timeMark, localPort, index int, r Remote) {
	idx := fmt.Sprintf("%d.%d.%d", timeMark, localPort, index)
	col := func(c int) string { return fmt.Sprintf("%s.4.1.1.%d.%s", lldp, c, idx) }
	m.integer(col(4), r.ChassisSubtype)
	m.octets(col(5), r.Chassis)
	m.integer(col(6), r.PortSubtype)
	m.octets(col(7), r.Port)
	m.octets(col(8), []byte(r.PortDesc))
	m.octets(col(9), []byte(r.SysName))
	m.octets(col(10), []byte("simulated"))
	m.octets(col(11), []byte{CapBridge | CapRouter | CapStation, 0})
	m.octets(col(12), []byte{r.Caps, 0})
	if r.Mgmt != "" {
		ip := net.ParseIP(r.Mgmt).To4()
		addr := fmt.Sprintf("1.4.%d.%d.%d.%d", ip[0], ip[1], ip[2], ip[3])
		m.integer(fmt.Sprintf("%s.4.2.1.3.%s.%s", lldp, idx, addr), 2)
		m.integer(fmt.Sprintf("%s.4.2.1.4.%s.%s", lldp, idx, addr), localPort)
	}
}
