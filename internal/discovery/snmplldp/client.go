package snmplldp

import (
	"context"
	"fmt"
	"strings"

	"github.com/gosnmp/gosnmp"
)

// Var is one variable an agent returned. Value is []byte for an OCTET
// STRING, int64 for INTEGER, uint64 for the counter and gauge types and
// string for an OBJECT IDENTIFIER.
type Var struct {
	OID   string
	Value any
}

// Client reads one SNMP agent. OIDs are numeric and dotted, without a
// leading dot.
type Client interface {
	// Get returns the variables among oids that exist; a missing one is
	// left out, not an error.
	Get(ctx context.Context, oids ...string) ([]Var, error)
	// Walk returns every variable below root in OID order.
	Walk(ctx context.Context, root string) ([]Var, error)
	Close() error
}

var authProtocols = map[AuthProtocol]gosnmp.SnmpV3AuthProtocol{
	NoAuth: gosnmp.NoAuth,
	MD5:    gosnmp.MD5,
	SHA:    gosnmp.SHA,
	SHA224: gosnmp.SHA224,
	SHA256: gosnmp.SHA256,
	SHA384: gosnmp.SHA384,
	SHA512: gosnmp.SHA512,
}

var privProtocols = map[PrivProtocol]gosnmp.SnmpV3PrivProtocol{
	NoPriv:  gosnmp.NoPriv,
	DES:     gosnmp.DES,
	AES:     gosnmp.AES,
	AES192:  gosnmp.AES192,
	AES256:  gosnmp.AES256,
	AES192C: gosnmp.AES192C,
	AES256C: gosnmp.AES256C,
}

// params turns cfg into the gosnmp settings for the agent at address. It
// does not connect.
func params(cfg Config, address string) *gosnmp.GoSNMP {
	g := &gosnmp.GoSNMP{
		Target:         address,
		Port:           cfg.Port,
		Transport:      "udp",
		Timeout:        cfg.Timeout,
		Retries:        cfg.Retries,
		MaxOids:        gosnmp.MaxOids,
		MaxRepetitions: 25,
	}
	switch cfg.Version {
	case V2c:
		g.Version = gosnmp.Version2c
		g.Community = cfg.Community
	case V3:
		u := cfg.USM
		g.Version = gosnmp.Version3
		g.SecurityModel = gosnmp.UserSecurityModel
		switch {
		case u.PrivProtocol != NoPriv:
			g.MsgFlags = gosnmp.AuthPriv
		case u.AuthProtocol != NoAuth:
			g.MsgFlags = gosnmp.AuthNoPriv
		default:
			g.MsgFlags = gosnmp.NoAuthNoPriv
		}
		g.SecurityParameters = &gosnmp.UsmSecurityParameters{
			UserName:                 u.User,
			AuthenticationProtocol:   authProtocols[u.AuthProtocol],
			AuthenticationPassphrase: u.AuthPassphrase,
			PrivacyProtocol:          privProtocols[u.PrivProtocol],
			PrivacyPassphrase:        u.PrivPassphrase,
		}
	}
	return g
}

// NewClient opens an SNMP client over UDP to the agent at address with the
// version, credentials, port, timeout and retries of cfg, whose zero fields
// must already carry their defaults, as Discover sets them.
func NewClient(ctx context.Context, cfg Config, address string) (Client, error) {
	g := params(cfg, address)
	g.Context = ctx
	if err := g.Connect(); err != nil {
		return nil, err
	}
	return &snmpClient{g: g}, nil
}

type snmpClient struct {
	g *gosnmp.GoSNMP
}

func (c *snmpClient) Get(ctx context.Context, oids ...string) ([]Var, error) {
	c.g.Context = ctx
	pkt, err := c.g.Get(oids)
	if err != nil {
		return nil, err
	}
	if pkt.Error != gosnmp.NoError {
		return nil, fmt.Errorf("agent answered %v", pkt.Error)
	}
	return vars(pkt.Variables), nil
}

func (c *snmpClient) Walk(ctx context.Context, root string) ([]Var, error) {
	c.g.Context = ctx
	var pdus []gosnmp.SnmpPDU
	var err error
	if c.g.Version == gosnmp.Version1 {
		pdus, err = c.g.WalkAll(root)
	} else {
		pdus, err = c.g.BulkWalkAll(root)
	}
	if err != nil {
		return nil, err
	}
	return vars(pdus), nil
}

func (c *snmpClient) Close() error { return c.g.Conn.Close() }

func vars(pdus []gosnmp.SnmpPDU) []Var {
	out := make([]Var, 0, len(pdus))
	for _, p := range pdus {
		v := Var{OID: strings.TrimPrefix(p.Name, ".")}
		switch p.Type {
		case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView, gosnmp.Null:
			continue
		case gosnmp.OctetString, gosnmp.BitString, gosnmp.Opaque:
			b, _ := p.Value.([]byte)
			v.Value = b
		case gosnmp.Integer:
			v.Value = gosnmp.ToBigInt(p.Value).Int64()
		case gosnmp.Counter32, gosnmp.Gauge32, gosnmp.TimeTicks, gosnmp.Counter64, gosnmp.Uinteger32:
			v.Value = gosnmp.ToBigInt(p.Value).Uint64()
		case gosnmp.ObjectIdentifier:
			s, _ := p.Value.(string)
			v.Value = strings.TrimPrefix(s, ".")
		case gosnmp.IPAddress:
			s, _ := p.Value.(string)
			v.Value = s
		default:
			v.Value = p.Value
		}
		out = append(out, v)
	}
	return out
}
