package kubectl_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/bpftool"
	"github.com/praetorianer777/netmap/internal/importer/iproute2"
	"github.com/praetorianer777/netmap/internal/importer/kubectl"
	"github.com/praetorianer777/netmap/internal/importer/lldpd"
	"github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestKubectlImportStagesCluster(t *testing.T) {
	req.Verifies(t, "NETMAP-R117")

	imp, ok := importer.Default().Get(kubectl.Name)
	if !ok {
		t.Fatal("kubectl importer is not registered")
	}
	input := readFile(t, fixture)
	reg := builtin(t)

	t.Run("without a cluster name", func(t *testing.T) {
		if _, err := importer.ImportFor(imp, input, source, ""); !errors.Is(err, importer.ErrHostNeeded) {
			t.Errorf("ImportFor without cluster name: error %v; want ErrHostNeeded", err)
		}
		if _, err := imp.Import(input, source); !errors.Is(err, importer.ErrHostNeeded) {
			t.Errorf("Import: error %v; want ErrHostNeeded", err)
		}
	})

	t.Run("staged as a pending import", func(t *testing.T) {
		g := graph.New(reg)
		pending := merge.NewPending(g, reg)
		frag, err := importer.ImportFor(imp, input, source, clusterName)
		if err != nil {
			t.Fatalf("ImportFor: %v", err)
		}
		staged, err := pending.Stage(frag, source)
		if err != nil {
			t.Fatalf("Stage: %v", err)
		}
		if len(g.Nodes()) != 0 {
			t.Errorf("staging changed the graph: %d nodes", len(g.Nodes()))
		}
		got := map[string][]string{}
		layers := map[string]graph.Layer{}
		for _, n := range staged.Preview.Nodes {
			if n.Action != merge.Add {
				t.Errorf("node %q: action %q; want add", n.ID, n.Action)
			}
			v := map[string]string{}
			for _, val := range n.Values {
				if val.New != nil {
					v[val.Name] = val.New.Value
				}
			}
			if v["cluster"] != clusterName {
				t.Errorf("node %q has cluster %q; want %q", n.ID, v["cluster"], clusterName)
			}
			key := v["name"]
			if v["namespace"] != "" {
				key = v["namespace"] + "/" + key
			}
			if v["kind"] != "" {
				key = v["kind"] + " " + key
			}
			got[n.Type] = append(got[n.Type], key)
			layers[n.Type] = n.Layer
		}
		want := map[string][]string{
			"k8s-node": {"cp-1", "worker-1", "worker-2"},
			"k8s-workload": {
				"DaemonSet kube-system/kube-proxy",
				"Pod kube-system/kube-apiserver-cp-1",
				"Pod shop/debug",
				"Deployment shop/web",
				"StatefulSet shop/db",
			},
			"k8s-service": {"shop/db", "shop/shop-lb", "shop/web"},
			"k8s-ingress": {"shop/shop"},
		}
		for typ := range want {
			slices.Sort(got[typ])
			slices.Sort(want[typ])
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("staged nodes =\n%v\nwant\n%v", got, want)
		}
		wantLayers := map[string]graph.Layer{"k8s-node": graph.L3, "k8s-workload": graph.Overlay, "k8s-service": graph.Overlay, "k8s-ingress": graph.Overlay}
		if !reflect.DeepEqual(layers, wantLayers) {
			t.Errorf("layers = %v; want %v", layers, wantLayers)
		}

		if err := pending.Confirm(staged.ID); err != nil {
			t.Fatalf("Confirm: %v", err)
		}
		other, err := importer.ImportFor(imp, input, source, "other-cluster")
		if err != nil {
			t.Fatalf("ImportFor: %v", err)
		}
		plan := mergeInto(t, g, reg, other)
		for _, c := range plan.Nodes {
			if !c.New {
				t.Errorf("second cluster's %s %q merged onto the first cluster's", c.Node.Type, c.Node.ID)
			}
		}
	})

	t.Run("other kinds ignored", func(t *testing.T) {
		frag := importInput(t, []byte(`{"apiVersion":"v1","kind":"List","items":[
			{"apiVersion":"v1","kind":"Secret","metadata":{"name":"token","namespace":"shop"},"data":{"k":"c2VjcmV0"}},
			{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"cfg","namespace":"shop"}},
			{"apiVersion":"batch/v1","kind":"Job","metadata":{"name":"migrate","namespace":"shop"}},
			{"apiVersion":"batch/v1","kind":"CronJob","metadata":{"name":"nightly","namespace":"shop"}},
			{"apiVersion":"v1","kind":"Node","metadata":{"name":"n1"}}]}`))
		if len(frag.Nodes) != 1 || frag.Nodes[0].Node.Type != "k8s-node" {
			t.Errorf("fragment = %+v; want the node only", frag.Nodes)
		}
	})

	t.Run("detect", func(t *testing.T) {
		if got := imp.Detect(input); got < 0.5 {
			t.Errorf("Detect(fixture) = %v; want high confidence", got)
		}
		if m, err := importer.Detect(input); err != nil || m.Importer.Name() != kubectl.Name {
			t.Errorf("importer.Detect(fixture) = %v, %v; want kubectl", m.Importer, err)
		}
		others := map[string]string{
			"ip -j -d addr": "../iproute2/testdata/web01-addr.json",
			"lldpctl json":  "../lldpd/testdata/leaf1.json",
			"bpftool net":   "../bpftool/testdata/web01-net.json",
			"netplan":       "../netplan/testdata/web01.yaml",
		}
		for name, file := range others {
			if got := imp.Detect(readFile(t, file)); got != importer.None {
				t.Errorf("Detect(%s) = %v; want None", name, got)
			}
		}
		for _, other := range []importer.Importer{iproute2.Importer{}, lldpd.Importer{}, netplan.Importer{}, bpftool.Importer{}} {
			if got := other.Detect(input); got != importer.None {
				t.Errorf("%s Detect(kubectl) = %v; want None", other.Name(), got)
			}
		}
		negative := map[string]string{
			"empty":         "",
			"empty list":    `{"kind":"List","items":[]}`,
			"array":         `[{"kind":"Pod","apiVersion":"v1"}]`,
			"single object": `{"kind":"Pod","apiVersion":"v1","metadata":{"name":"p"}}`,
			"unknown kinds": `{"kind":"List","items":[{"kind":"Secret","apiVersion":"v1"}]}`,
			"not json":      `{"kind":"List","items":[`,
		}
		for name, in := range negative {
			if got := imp.Detect([]byte(in)); got != importer.None {
				t.Errorf("Detect(%s) = %v; want None", name, got)
			}
		}
		if got := imp.Detect([]byte(`{"apiVersion":"v1","kind":"PodList","items":[{"apiVersion":"v1","kind":"Pod"}]}`)); got < 0.5 {
			t.Errorf("Detect(PodList) = %v; want high confidence", got)
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		bad := map[string]string{
			"empty":             "",
			"not json":          `{"kind":"List","items":[`,
			"array":             `[]`,
			"not a list":        `{"kind":"Pod","metadata":{"name":"p","namespace":"x"}}`,
			"item without kind": `{"kind":"List","items":[{"metadata":{"name":"p"}}]}`,
			"item not object":   `{"kind":"List","items":["Pod"]}`,
			"no name":           `{"kind":"List","items":[{"kind":"Node","metadata":{}}]}`,
			"no metadata":       `{"kind":"List","items":[{"kind":"Service"}]}`,
			"no namespace":      `{"kind":"List","items":[{"kind":"Pod","metadata":{"name":"p"}}]}`,
			"wrong type":        `{"kind":"List","items":[{"kind":"Pod","metadata":{"name":"p","namespace":"x","labels":[]}}]}`,
		}
		for name, in := range bad {
			if _, err := importer.ImportFor(imp, []byte(in), source, clusterName); !errors.Is(err, kubectl.ErrInvalid) {
				t.Errorf("Import(%s) error = %v; want ErrInvalid", name, err)
			}
		}
	})
}
