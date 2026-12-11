package kubectl_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestKubectlWorkloadsRideOverNodes(t *testing.T) {
	req.Verifies(t, "NETMAP-R119")

	reg := builtin(t)
	workloadKey := func(n importer.NodeEntry) string {
		a := attrs(n)
		if n.Node.Type == "k8s-workload" {
			return a["namespace"] + "/" + a["kind"] + "/" + a["name"]
		}
		return a["name"]
	}

	t.Run("fake cluster", func(t *testing.T) {
		frag := importInput(t, readFile(t, fixture))
		node := func(name, addrs, cidrs string) map[string]string {
			return map[string]string{"cluster": clusterName, "name": name, "addresses": addrs, "pod-cidrs": cidrs}
		}
		wantNodes := map[string]map[string]string{
			"cp-1":     node("cp-1", "192.0.2.11", "10.244.0.0/24"),
			"worker-1": node("worker-1", "192.0.2.21", "10.244.1.0/24"),
			"worker-2": node("worker-2", "192.0.2.22", "10.244.2.0/24"),
		}
		if got := byKey(frag, "k8s-node", "name"); !reflect.DeepEqual(got, wantNodes) {
			t.Errorf("nodes =\n%v\nwant\n%v", got, wantNodes)
		}
		for _, n := range frag.Nodes {
			if n.Node.Type == "k8s-node" && n.Node.Layer != graph.L3 {
				t.Errorf("node %q on layer %q; want l3", n.Node.ID, n.Node.Layer)
			}
		}

		got := ridesOver(frag, "k8s-workload", workloadKey)
		for _, l := range got {
			slices.Sort(l)
		}
		want := map[string][]string{
			"shop/Deployment/web":                 {"k8s-node worker-1", "k8s-node worker-2"},
			"shop/StatefulSet/db":                 {"k8s-node worker-2"},
			"shop/Pod/debug":                      {"k8s-node worker-1"},
			"kube-system/DaemonSet/kube-proxy":    {"k8s-node cp-1", "k8s-node worker-1", "k8s-node worker-2"},
			"kube-system/Pod/kube-apiserver-cp-1": {"k8s-node cp-1"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("workloads ride over\n%v\nwant\n%v", got, want)
		}

		g := graph.New(reg)
		mergeInto(t, g, reg, frag)
		for _, n := range g.Nodes() {
			if n.Type != "k8s-workload" {
				continue
			}
			for _, lower := range g.RidesOver(n.ID) {
				if l, _ := g.Node(lower); l.Type != "k8s-node" {
					t.Errorf("workload %q rides over %s %q; want k8s-node", n.ID, l.Type, lower)
				}
			}
		}
	})

	t.Run("dual stack and unknown node", func(t *testing.T) {
		frag := importInput(t, []byte(`{"apiVersion":"v1","kind":"List","items":[
			{"apiVersion":"v1","kind":"Node","metadata":{"name":"n1"},
				"spec":{"podCIDR":"10.244.0.0/24","podCIDRs":["fd00:10:244::/64","10.244.0.0/24"]},
				"status":{"addresses":[{"type":"Hostname","address":"n1"},{"type":"InternalIP","address":"2001:db8::11"},
					{"type":"ExternalIP","address":"203.0.113.11"},{"type":"InternalIP","address":"192.0.2.11"},{"type":"InternalDNS","address":"n1.example.test"}]}},
			{"apiVersion":"v1","kind":"Node","metadata":{"name":"n2"},"spec":{"podCIDR":"10.244.1.0/24"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"p","namespace":"a"},"spec":{"nodeName":"gone"},"status":{"phase":"Running"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"q","namespace":"a"},"status":{"phase":"Pending"}}]}`))
		wantNodes := map[string]map[string]string{
			"n1":   {"cluster": clusterName, "name": "n1", "addresses": "192.0.2.11, 203.0.113.11, 2001:db8::11", "pod-cidrs": "10.244.0.0/24, fd00:10:244::/64"},
			"n2":   {"cluster": clusterName, "name": "n2", "pod-cidrs": "10.244.1.0/24"},
			"gone": {"cluster": clusterName, "name": "gone"},
		}
		if got := byKey(frag, "k8s-node", "name"); !reflect.DeepEqual(got, wantNodes) {
			t.Errorf("nodes =\n%v\nwant\n%v", got, wantNodes)
		}
		want := map[string][]string{"a/Pod/p": {"k8s-node gone"}}
		if got := ridesOver(frag, "k8s-workload", workloadKey); !reflect.DeepEqual(got, want) {
			t.Errorf("workloads ride over %v; want %v (a pending pod on no node rides over nothing)", got, want)
		}
	})
}
