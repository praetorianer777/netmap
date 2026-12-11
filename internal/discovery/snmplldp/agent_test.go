package snmplldp_test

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

// agent is a simulated SNMP agent: it answers Get, GetNext and GetBulk over
// UDP from a fixed table of variables, as v2c with a community and as v3
// with one USM user (SHA authentication, AES privacy) including engine
// discovery. A silent agent reads requests and never answers, as an agent
// behind a firewall that drops them.
type agent struct {
	conn      *net.UDPConn
	community string
	user      string
	authPass  string
	privPass  string
	engineID  string
	requests  atomic.Int64
	done      chan struct{}

	mu     sync.Mutex
	silent bool
	vars   []gosnmp.SnmpPDU
	errs   []error
}

const (
	community = "lab-ro"
	v3User    = "netmap"
	v3Auth    = "auth-passphrase"
	v3Priv    = "priv-passphrase"
)

// startAgents binds one agent per loopback address, all on one UDP port,
// because an LLDP management address carries no port and discovery uses one
// port for every device. Linux routes all of 127.0.0.0/8 to loopback.
func startAgents(t *testing.T, addrs []string) (uint16, []*agent) {
	t.Helper()
	for range 20 {
		first, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(addrs[0])})
		if err != nil {
			t.Fatalf("listen on %s: %v", addrs[0], err)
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
		agents := make([]*agent, len(conns))
		for i, c := range conns {
			a := &agent{
				conn:      c,
				community: community,
				user:      v3User,
				authPass:  v3Auth,
				privPass:  v3Priv,
				engineID:  fmt.Sprintf("\x80\x00\x1f\x88\x04sim%d", i),
				done:      make(chan struct{}),
			}
			agents[i] = a
			go a.serve()
			t.Cleanup(func() {
				a.conn.Close()
				<-a.done
				a.mu.Lock()
				defer a.mu.Unlock()
				for _, err := range a.errs {
					t.Errorf("agent %s: %v", addrs[i], err)
				}
			})
		}
		return uint16(port), agents
	}
	t.Fatalf("no UDP port free on all of %v", addrs)
	return 0, nil
}

func (a *agent) set(vars []gosnmp.SnmpPDU) {
	slices.SortFunc(vars, func(x, y gosnmp.SnmpPDU) int { return compareOID(x.Name, y.Name) })
	a.mu.Lock()
	a.vars = vars
	a.mu.Unlock()
}

func (a *agent) silence() {
	a.mu.Lock()
	a.silent = true
	a.mu.Unlock()
}

func (a *agent) fail(err error) {
	a.mu.Lock()
	a.errs = append(a.errs, err)
	a.mu.Unlock()
}

func (a *agent) serve() {
	defer close(a.done)
	buf := make([]byte, 65535)
	for {
		n, from, err := a.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		a.requests.Add(1)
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

func (a *agent) handle(msg []byte) ([]byte, error) {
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

	usm := a.usm()
	if err := usm.InitSecurityKeys(); err != nil {
		return nil, err
	}
	dec := &gosnmp.GoSNMP{
		Version:            gosnmp.Version3,
		SecurityModel:      gosnmp.UserSecurityModel,
		MsgFlags:           gosnmp.AuthPriv,
		SecurityParameters: usm,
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
	if err := reply.InitSecurityKeys(); err != nil {
		return nil, err
	}
	reply.PrivacyParameters = []byte(fmt.Sprintf("salt%04d", a.requests.Load()%10000))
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

func (a *agent) usm() *gosnmp.UsmSecurityParameters {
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

func (a *agent) answer(req *gosnmp.SnmpPacket) []gosnmp.SnmpPDU {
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

func (a *agent) get(name string) gosnmp.SnmpPDU {
	for _, v := range a.vars {
		if compareOID(v.Name, name) == 0 {
			return v
		}
	}
	return gosnmp.SnmpPDU{Name: name, Type: gosnmp.NoSuchObject}
}

func (a *agent) next(name string) gosnmp.SnmpPDU {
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

// mib builds the variables of a simulated LLDP device.
type mib struct {
	vars []gosnmp.SnmpPDU
}

const lldp = ".1.0.8802.1.1.2.1"

// Capability octets of LldpSystemCapabilitiesMap.
const (
	capRouter  = 0x08
	capBridge  = 0x20
	capStation = 0x01
)

func (m *mib) octets(oid string, v []byte) {
	m.vars = append(m.vars, gosnmp.SnmpPDU{Name: oid, Type: gosnmp.OctetString, Value: v})
}

func (m *mib) integer(oid string, v int) {
	m.vars = append(m.vars, gosnmp.SnmpPDU{Name: oid, Type: gosnmp.Integer, Value: v})
}

func (m *mib) local(sysName string, chassisMAC string, caps byte) {
	mac, _ := net.ParseMAC(chassisMAC)
	m.octets(".1.3.6.1.2.1.1.5.0", []byte(sysName))
	m.integer(lldp+".3.1.0", 4)
	m.octets(lldp+".3.2.0", mac)
	m.octets(lldp+".3.3.0", []byte(sysName))
	m.octets(lldp+".3.6.0", []byte{caps, 0})
}

func (m *mib) port(num int, ifName, desc string) {
	m.integer(fmt.Sprintf("%s.3.7.1.2.%d", lldp, num), 5)
	m.octets(fmt.Sprintf("%s.3.7.1.3.%d", lldp, num), []byte(ifName))
	m.octets(fmt.Sprintf("%s.3.7.1.4.%d", lldp, num), []byte(desc))
}

type remote struct {
	chassisSubtype int
	chassis        []byte
	portSubtype    int
	port           []byte
	portDesc       string
	sysName        string
	caps           byte
	mgmt           string
}

func macBytes(s string) []byte {
	mac, _ := net.ParseMAC(s)
	return mac
}

func (m *mib) remote(timeMark, localPort, index int, r remote) {
	idx := fmt.Sprintf("%d.%d.%d", timeMark, localPort, index)
	col := func(c int) string { return fmt.Sprintf("%s.4.1.1.%d.%s", lldp, c, idx) }
	m.integer(col(4), r.chassisSubtype)
	m.octets(col(5), r.chassis)
	m.integer(col(6), r.portSubtype)
	m.octets(col(7), r.port)
	m.octets(col(8), []byte(r.portDesc))
	m.octets(col(9), []byte(r.sysName))
	m.octets(col(10), []byte("simulated"))
	m.octets(col(11), []byte{capBridge | capRouter | capStation, 0})
	m.octets(col(12), []byte{r.caps, 0})
	if r.mgmt != "" {
		ip := net.ParseIP(r.mgmt).To4()
		addr := fmt.Sprintf("1.4.%d.%d.%d.%d", ip[0], ip[1], ip[2], ip[3])
		m.integer(fmt.Sprintf("%s.4.2.1.3.%s.%s", lldp, idx, addr), 2)
		m.integer(fmt.Sprintf("%s.4.2.1.4.%s.%s", lldp, idx, addr), localPort)
	}
}
