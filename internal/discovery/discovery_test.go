package discovery_test

import (
	"context"
	"errors"
	"net"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/discovery"
	"github.com/praetorianer777/netmap/internal/discovery/snmplldp"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/lldpd"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const (
	leafAddr  = "10.0.0.11"
	spineAddr = "10.0.0.1"
	lldp      = "1.0.8802.1.1.2.1"
)

// fakeClient serves a fixed set of variables, given in OID order.
type fakeClient struct{ vars []snmplldp.Var }

func (c fakeClient) Get(_ context.Context, oids ...string) ([]snmplldp.Var, error) {
	var out []snmplldp.Var
	for _, v := range c.vars {
		if slices.Contains(oids, v.OID) {
			out = append(out, v)
		}
	}
	return out, nil
}

func (c fakeClient) Walk(_ context.Context, root string) ([]snmplldp.Var, error) {
	var out []snmplldp.Var
	for _, v := range c.vars {
		if strings.HasPrefix(v.OID, root+".") {
			out = append(out, v)
		}
	}
	return out, nil
}

func (fakeClient) Close() error { return nil }

func mac(s string) []byte {
	hw, err := net.ParseMAC(s)
	if err != nil {
		panic(err)
	}
	return hw
}

// leaf is the agent of leaf1.fra1, the switch the lldpd fixture
// testdata/single.json sees from web01. It reports web01 on Ethernet12
// and spine1.fra1, whose agent at spineAddr never answers, on Ethernet1.
var leaf = fakeClient{vars: []snmplldp.Var{
	{OID: "1.3.6.1.2.1.1.5.0", Value: []byte("leaf1.fra1")},
	{OID: lldp + ".3.1.0", Value: int64(4)},
	{OID: lldp + ".3.2.0", Value: mac("0c:29:ef:4a:00:01")},
	{OID: lldp + ".3.6.0", Value: []byte{0x28, 0}},
	{OID: lldp + ".3.7.1.2.1", Value: int64(5)},
	{OID: lldp + ".3.7.1.2.12", Value: int64(5)},
	{OID: lldp + ".3.7.1.3.1", Value: []byte("Ethernet1")},
	{OID: lldp + ".3.7.1.3.12", Value: []byte("Ethernet12")},
	{OID: lldp + ".4.1.1.4.0.1.1", Value: int64(4)},
	{OID: lldp + ".4.1.1.4.0.12.2", Value: int64(7)},
	{OID: lldp + ".4.1.1.5.0.1.1", Value: mac("0c:29:ef:4a:00:fe")},
	{OID: lldp + ".4.1.1.5.0.12.2", Value: []byte("web01-chassis")},
	{OID: lldp + ".4.1.1.6.0.1.1", Value: int64(5)},
	{OID: lldp + ".4.1.1.6.0.12.2", Value: int64(5)},
	{OID: lldp + ".4.1.1.7.0.1.1", Value: []byte("et-0/0/1")},
	{OID: lldp + ".4.1.1.7.0.12.2", Value: []byte("eno1")},
	{OID: lldp + ".4.1.1.9.0.1.1", Value: []byte("spine1.fra1")},
	{OID: lldp + ".4.1.1.9.0.12.2", Value: []byte("web01")},
	{OID: lldp + ".4.1.1.12.0.1.1", Value: []byte{0x08, 0}},
	{OID: lldp + ".4.1.1.12.0.12.2", Value: []byte{0x01, 0}},
	{OID: lldp + ".4.2.1.3.0.1.1.1.4.10.0.0.1", Value: int64(2)},
}}

var errNoAnswer = errors.New("request timeout")

func snmpRun() discovery.Run {
	return snmplldp.Config{
		Seeds:     []string{leafAddr},
		Version:   snmplldp.V2c,
		Community: "public",
		HopLimit:  1,
		Dial: func(_ context.Context, _ snmplldp.Config, address string) (snmplldp.Client, error) {
			if address == leafAddr {
				return leaf, nil
			}
			return nil, errNoAnswer
		},
	}.Run()
}

type runFunc func(ctx context.Context) (discovery.Result, error)

func (runFunc) Source() string { return "discovery:fake" }

func (f runFunc) Discover(ctx context.Context) (discovery.Result, error) { return f(ctx) }

func newGraph(t *testing.T) (*graph.Graph, *types.Registry) {
	t.Helper()
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	return graph.New(reg), reg
}

// hostnames returns, per hostname, how many nodes of g carry it.
func hostnames(g *graph.Graph) map[string]int {
	m := map[string]int{}
	for _, n := range g.Nodes() {
		if v, ok := g.Attr(n.ID, graph.Observed, "hostname"); ok {
			m[v.Value]++
		}
	}
	return m
}

func checkDeviceErrors(t *testing.T, errs []discovery.DeviceError) {
	t.Helper()
	if len(errs) != 1 || errs[0].Address != spineAddr || !errors.Is(errs[0], errNoAnswer) {
		t.Errorf("device errors = %v; want one for %s", errs, spineAddr)
	}
}

func TestDiscoveryResultIsPreview(t *testing.T) {
	req.Verifies(t, "NETMAP-R30")

	g, reg := newGraph(t)
	p := merge.NewPending(g, reg)

	s, errs, err := discovery.Stage(t.Context(), p, snmpRun())
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	checkDeviceErrors(t, errs)
	if len(g.Nodes()) != 0 || len(g.Links()) != 0 {
		t.Fatalf("graph holds %d nodes and %d links after Stage; want none", len(g.Nodes()), len(g.Links()))
	}
	if s.Source != snmplldp.DefaultSource {
		t.Errorf("staged source = %q; want %q", s.Source, snmplldp.DefaultSource)
	}
	if got, err := p.Get(s.ID); err != nil || got.ID != s.ID {
		t.Errorf("Get(%q) = %v, %v; want the staged import", s.ID, got.ID, err)
	}

	var hosts, ifaces []string
	for _, e := range slices.Concat(s.Preview.Nodes, s.Preview.Links) {
		if e.Action != merge.Add {
			t.Errorf("%s %s: action %q; want add", e.Type, e.ID, e.Action)
		}
		for _, v := range e.Values {
			if v.Action != merge.Add || v.State != graph.Observed || v.New == nil || v.New.Source != snmplldp.DefaultSource {
				t.Errorf("%s %s value %s = %+v; want an observed add from %s", e.Type, e.ID, v.Name, v, snmplldp.DefaultSource)
			}
			if v.Name == "hostname" {
				hosts = append(hosts, e.Type+" "+v.New.Value)
			}
			if v.Name == "name" {
				ifaces = append(ifaces, v.New.Value)
			}
		}
	}
	slices.Sort(hosts)
	slices.Sort(ifaces)
	if want := []string{"router spine1.fra1", "server web01", "switch leaf1.fra1"}; !slices.Equal(hosts, want) {
		t.Errorf("previewed devices = %v; want %v", hosts, want)
	}
	if want := []string{"Ethernet1", "Ethernet12", "eno1", "et-0/0/1"}; !slices.Equal(ifaces, want) {
		t.Errorf("previewed interfaces = %v; want %v", ifaces, want)
	}
	if len(s.Preview.Links) != 2 {
		t.Errorf("previewed links = %d; want 2", len(s.Preview.Links))
	}

	if err := p.Confirm(s.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if len(g.Nodes()) != len(s.Preview.Nodes) || len(g.Links()) != len(s.Preview.Links) {
		t.Fatalf("graph holds %d nodes and %d links; want the %d and %d previewed",
			len(g.Nodes()), len(g.Links()), len(s.Preview.Nodes), len(s.Preview.Links))
	}
	for _, e := range slices.Concat(s.Preview.Nodes, s.Preview.Links) {
		for _, v := range e.Values {
			got, ok := g.Attr(e.ID, graph.Observed, v.Name)
			if !ok || got.Value != v.New.Value || got.Source != snmplldp.DefaultSource {
				t.Errorf("%s observed %s = %+v, %v; want %q from %s", e.ID, v.Name, got, ok, v.New.Value, snmplldp.DefaultSource)
			}
		}
	}

	again, errs, err := discovery.Stage(t.Context(), p, snmpRun())
	if err != nil {
		t.Fatalf("second Stage: %v", err)
	}
	checkDeviceErrors(t, errs)
	if !again.Preview.Empty() {
		t.Errorf("second run previews %+v; want no change", again.Preview)
	}
}

func TestDiscoveryMatchesPastedImport(t *testing.T) {
	g, reg := newGraph(t)
	p := merge.NewPending(g, reg)

	input, err := os.ReadFile("../importer/lldpd/testdata/single.json")
	if err != nil {
		t.Fatal(err)
	}
	frag, err := lldpd.Importer{}.ImportHost(input, "web01", "web01")
	if err != nil {
		t.Fatalf("lldpd Import: %v", err)
	}
	pasted, err := p.Stage(frag, "web01")
	if err != nil {
		t.Fatalf("Stage pasted import: %v", err)
	}
	if err := p.Confirm(pasted.ID); err != nil {
		t.Fatalf("Confirm pasted import: %v", err)
	}
	nodes, links := len(g.Nodes()), len(g.Links())

	s, _, err := discovery.Stage(t.Context(), p, snmpRun())
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	added := map[merge.Action]int{}
	for _, e := range s.Preview.Nodes {
		added[e.Action]++
	}
	// New: spine1.fra1 with et-0/0/1, and leaf1.fra1's Ethernet1 towards it.
	if added[merge.Add] != 3 {
		t.Errorf("preview adds %d nodes; want 3: %+v", added[merge.Add], s.Preview.Nodes)
	}
	for _, e := range s.Preview.Nodes {
		if e.Action != merge.Change {
			continue
		}
		if _, ok := g.Node(e.ID); !ok {
			t.Errorf("changed node %s is not in the graph", e.ID)
		}
	}

	if err := p.Confirm(s.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if got, want := len(g.Nodes()), nodes+3; got != want {
		t.Errorf("graph holds %d nodes; want %d", got, want)
	}
	if got, want := len(g.Links()), links+1; got != want {
		t.Errorf("graph holds %d links; want %d", got, want)
	}
	for host, n := range hostnames(g) {
		if n != 1 {
			t.Errorf("%d nodes carry hostname %s; want 1", n, host)
		}
	}
	for _, n := range g.Nodes() {
		if v, ok := g.Attr(n.ID, graph.Observed, "hostname"); ok && v.Value == "leaf1.fra1" {
			if v.Source != snmplldp.DefaultSource {
				t.Errorf("leaf1.fra1 hostname source = %q; want %q", v.Source, snmplldp.DefaultSource)
			}
		}
	}
}

func TestStageNothingFound(t *testing.T) {
	g, reg := newGraph(t)
	p := merge.NewPending(g, reg)
	failed := []discovery.DeviceError{{Address: spineAddr, Err: errNoAnswer}}
	run := runFunc(func(context.Context) (discovery.Result, error) {
		return discovery.Result{Errors: failed}, nil
	})

	s, errs, err := discovery.Stage(t.Context(), p, run)
	if !errors.Is(err, discovery.ErrNothingFound) {
		t.Errorf("Stage error = %v; want ErrNothingFound", err)
	}
	if s.ID != "" {
		t.Errorf("Stage staged %q; want nothing", s.ID)
	}
	checkDeviceErrors(t, errs)
}

func TestStageRunFails(t *testing.T) {
	g, reg := newGraph(t)
	p := merge.NewPending(g, reg)
	partial := importer.Fragment{Nodes: []importer.NodeEntry{{
		Node:  graph.Node{ID: "n", Type: "server", Layer: graph.Physical},
		Attrs: []graph.AttrValue{{Name: "hostname", State: graph.Observed, Value: "web01", Source: "discovery:fake"}},
	}}}
	run := runFunc(func(context.Context) (discovery.Result, error) {
		return discovery.Result{Fragment: partial}, context.Canceled
	})

	s, _, err := discovery.Stage(t.Context(), p, run)
	if !errors.Is(err, context.Canceled) || s.ID != "" {
		t.Errorf("Stage = %q, %v; want nothing staged and context.Canceled", s.ID, err)
	}
}

// countingStager stages into a Pending and counts the fragments it is
// handed.
type countingStager struct {
	p     *merge.Pending
	calls int
}

func (c *countingStager) Stage(frag importer.Fragment, source string) (merge.Staged, error) {
	c.calls++
	return c.p.Stage(frag, source)
}

func TestInterruptedDiscoveryRunStagesNothing(t *testing.T) {
	req.Verifies(t, "NETMAP-R98")

	partial := importer.Fragment{Nodes: []importer.NodeEntry{{
		Node:  graph.Node{ID: "n", Type: "server", Layer: graph.Physical},
		Attrs: []graph.AttrValue{{Name: "hostname", State: graph.Observed, Value: "web01", Source: "discovery:fake"}},
	}}}
	failed := []discovery.DeviceError{{Address: spineAddr, Err: errNoAnswer}}
	errAgent := errors.New("agent closed the session")

	tests := []struct {
		name   string
		run    func(ctx context.Context, cancel context.CancelFunc) (discovery.Result, error)
		reason discovery.Reason
		err    error
	}{
		{
			name: "cancelled",
			run: func(ctx context.Context, cancel context.CancelFunc) (discovery.Result, error) {
				cancel()
				return discovery.Result{Fragment: partial, Errors: failed}, ctx.Err()
			},
			reason: discovery.Cancelled,
			err:    context.Canceled,
		},
		{
			name: "cancelled but the run reports no error",
			run: func(_ context.Context, cancel context.CancelFunc) (discovery.Result, error) {
				cancel()
				return discovery.Result{Fragment: partial, Errors: failed}, nil
			},
			reason: discovery.Cancelled,
			err:    context.Canceled,
		},
		{
			name: "error",
			run: func(context.Context, context.CancelFunc) (discovery.Result, error) {
				return discovery.Result{Fragment: partial, Errors: failed}, errAgent
			},
			reason: discovery.Failed,
			err:    errAgent,
		},
		{
			name: "nothing found",
			run: func(context.Context, context.CancelFunc) (discovery.Result, error) {
				return discovery.Result{Errors: failed}, nil
			},
			reason: discovery.NothingFound,
			err:    discovery.ErrNothingFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g, reg := newGraph(t)
			st := &countingStager{p: merge.NewPending(g, reg)}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			run := runFunc(func(ctx context.Context) (discovery.Result, error) { return tt.run(ctx, cancel) })

			s, errs, err := discovery.Stage(ctx, st, run)
			if s.ID != "" || st.calls != 0 {
				t.Errorf("Stage staged %q after %d stage calls; want nothing staged", s.ID, st.calls)
			}
			if !errors.Is(err, tt.err) {
				t.Errorf("Stage error = %v; want %v", err, tt.err)
			}
			if got := discovery.Why(err); got != tt.reason {
				t.Errorf("Why(%v) = %q; want %q", err, got, tt.reason)
			}
			checkDeviceErrors(t, errs)
		})
	}

	t.Run("finished", func(t *testing.T) {
		g, reg := newGraph(t)
		st := &countingStager{p: merge.NewPending(g, reg)}
		s, errs, err := discovery.Stage(t.Context(), st, snmpRun())
		if err != nil || discovery.Why(err) != "" {
			t.Fatalf("Stage: %v (reason %q); want a staged import", err, discovery.Why(err))
		}
		if _, err := st.p.Get(s.ID); err != nil {
			t.Errorf("Get(%q): %v; want the staged import", s.ID, err)
		}
		checkDeviceErrors(t, errs)
	})
}
