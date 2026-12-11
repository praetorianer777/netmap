package kubectl_test

import (
	"reflect"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestKubectlWorkloadsFoldPods(t *testing.T) {
	req.Verifies(t, "NETMAP-R118")

	reg := builtin(t)

	t.Run("fake cluster", func(t *testing.T) {
		frag := importInput(t, readFile(t, fixture))
		got := withoutPolicies(byKey(frag, "k8s-workload", "namespace", "kind", "name"))
		w := func(ns, kind, name, replicas, ips string) map[string]string {
			m := map[string]string{"cluster": clusterName, "namespace": ns, "kind": kind, "name": name, "replicas": replicas}
			if ips != "" {
				m["pod-ips"] = ips
			}
			return m
		}
		want := map[string]map[string]string{
			"shop/Deployment/web":                 w("shop", "Deployment", "web", "2", "10.244.1.10, 10.244.2.10"),
			"shop/StatefulSet/db":                 w("shop", "StatefulSet", "db", "1", "10.244.2.20"),
			"shop/Pod/debug":                      w("shop", "Pod", "debug", "1", "10.244.1.40"),
			"kube-system/DaemonSet/kube-proxy":    w("kube-system", "DaemonSet", "kube-proxy", "3", "192.0.2.11, 192.0.2.21, 192.0.2.22"),
			"kube-system/Pod/kube-apiserver-cp-1": w("kube-system", "Pod", "kube-apiserver-cp-1", "1", "192.0.2.11"),
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("workloads =\n%v\nwant\n%v", got, want)
		}
		for _, n := range frag.Nodes {
			if n.Node.Type == "k8s-workload" && n.Node.Layer != graph.Overlay {
				t.Errorf("workload %q on layer %q; want overlay", n.Node.ID, n.Node.Layer)
			}
		}
		if plan := mergeInto(t, graph.New(reg), reg, frag); len(plan.Nodes) == 0 {
			t.Error("fragment merges into nothing")
		}
	})

	t.Run("folding", func(t *testing.T) {
		frag := importInput(t, []byte(`{"apiVersion":"v1","kind":"List","items":[
			{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"idle","namespace":"a"},"spec":{"replicas":0}},
			{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"api","namespace":"a"},"spec":{}},
			{"apiVersion":"apps/v1","kind":"ReplicaSet","metadata":{"name":"api-1a2b","namespace":"a",
				"ownerReferences":[{"kind":"Deployment","name":"api","controller":true}]}},
			{"apiVersion":"apps/v1","kind":"ReplicaSet","metadata":{"name":"bare","namespace":"a"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"api-1a2b-x","namespace":"a",
				"ownerReferences":[{"kind":"ReplicaSet","name":"api-1a2b","controller":true}]},
				"status":{"phase":"Running","podIP":"2001:db8::1"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"gone-9f8e-y","namespace":"a","labels":{"pod-template-hash":"9f8e"},
				"ownerReferences":[{"kind":"ReplicaSet","name":"gone-9f8e","controller":true}]},
				"status":{"phase":"Running","podIPs":[{"ip":"10.1.0.2"},{"ip":"2001:db8::2"}]}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"bare-z","namespace":"a",
				"ownerReferences":[{"kind":"ReplicaSet","name":"bare","controller":true}]},"status":{"phase":"Running"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"job-q","namespace":"a",
				"ownerReferences":[{"kind":"Job","name":"job","controller":true}]},"status":{"phase":"Running","podIP":"10.1.0.3"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"op-0","namespace":"a",
				"ownerReferences":[{"kind":"Cluster","name":"pg","controller":true}]},"status":{"phase":"Running"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"done","namespace":"a"},"status":{"phase":"Succeeded","podIP":"10.1.0.4"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"waiting","namespace":"a",
				"ownerReferences":[{"kind":"Deployment","name":"ignored","controller":false}]},"status":{"phase":"Pending"}}]}`))
		got := withoutPolicies(byKey(frag, "k8s-workload", "namespace", "kind", "name"))
		want := map[string]map[string]string{
			"a/Deployment/idle": {"cluster": clusterName, "namespace": "a", "kind": "Deployment", "name": "idle", "replicas": "0"},
			"a/Deployment/api":  {"cluster": clusterName, "namespace": "a", "kind": "Deployment", "name": "api", "replicas": "1", "pod-ips": "2001:db8::1"},
			"a/Deployment/gone": {"cluster": clusterName, "namespace": "a", "kind": "Deployment", "name": "gone", "pod-ips": "10.1.0.2, 2001:db8::2"},
			"a/Pod/waiting":     {"cluster": clusterName, "namespace": "a", "kind": "Pod", "name": "waiting", "replicas": "1"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("workloads =\n%v\nwant\n%v", got, want)
		}
		if len(frag.Nodes) != len(want) {
			t.Errorf("fragment has %d nodes; want the %d workloads only", len(frag.Nodes), len(want))
		}
	})
}

// withoutPolicies drops the attributes NETMAP-R121 adds, which
// TestKubectlNetworkPoliciesOnWorkloads checks.
func withoutPolicies(workloads map[string]map[string]string) map[string]map[string]string {
	for _, a := range workloads {
		delete(a, "network-policies")
		delete(a, "ingress-restricted")
		delete(a, "egress-restricted")
	}
	return workloads
}
