package kubectl_test

import (
	"reflect"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestKubectlNetworkPoliciesOnWorkloads(t *testing.T) {
	req.Verifies(t, "NETMAP-R121")

	reg := builtin(t)
	policyAttrs := func(workloads map[string]map[string]string) map[string]map[string]string {
		out := map[string]map[string]string{}
		for k, a := range workloads {
			out[k] = map[string]string{"ingress-restricted": a["ingress-restricted"], "egress-restricted": a["egress-restricted"]}
			if v, ok := a["network-policies"]; ok {
				out[k]["network-policies"] = v
			}
		}
		return out
	}
	p := func(names, in, out string) map[string]string {
		m := map[string]string{"ingress-restricted": in, "egress-restricted": out}
		if names != "" {
			m["network-policies"] = names
		}
		return m
	}

	t.Run("fake cluster", func(t *testing.T) {
		frag := importInput(t, readFile(t, fixture))
		got := policyAttrs(byKey(frag, "k8s-workload", "namespace", "kind", "name"))
		want := map[string]map[string]string{
			"shop/Deployment/web":                 p("deny-egress", "false", "true"),
			"shop/StatefulSet/db":                 p("db-from-web", "true", "false"),
			"shop/Pod/debug":                      p("deny-egress", "false", "true"),
			"kube-system/DaemonSet/kube-proxy":    p("", "false", "false"),
			"kube-system/Pod/kube-apiserver-cp-1": p("", "false", "false"),
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("policies on workloads =\n%v\nwant\n%v", got, want)
		}
		for _, n := range frag.Nodes {
			if n.Node.Type == "k8s-network-policy" || n.Node.Type == "NetworkPolicy" {
				t.Errorf("policy %q became an element", n.Node.ID)
			}
		}
		mergeInto(t, graph.New(reg), reg, frag)
	})

	t.Run("selectors and policy types", func(t *testing.T) {
		frag := importInput(t, []byte(`{"apiVersion":"v1","kind":"List","items":[
			{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"api","namespace":"a"},
				"spec":{"template":{"metadata":{"labels":{"app":"api","tier":"front"}}}}},
			{"apiVersion":"apps/v1","kind":"StatefulSet","metadata":{"name":"db","namespace":"a"},
				"spec":{"template":{"metadata":{"labels":{"app":"db"}}}}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"tool","namespace":"a","labels":{"app":"tool","env":"dev"}},"status":{"phase":"Running"}},
			{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"api","namespace":"b"},
				"spec":{"template":{"metadata":{"labels":{"app":"api","tier":"front"}}}}},
			{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicy","metadata":{"name":"front-in","namespace":"a"},
				"spec":{"podSelector":{"matchLabels":{"tier":"front"}},"ingress":[{}]}},
			{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicy","metadata":{"name":"no-dev-out","namespace":"a"},
				"spec":{"podSelector":{"matchExpressions":[{"key":"env","operator":"In","values":["dev","test"]}]},"egress":[{}]}},
			{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicy","metadata":{"name":"labelled","namespace":"a"},
				"spec":{"podSelector":{"matchExpressions":[{"key":"app","operator":"Exists"},{"key":"env","operator":"DoesNotExist"},
					{"key":"tier","operator":"NotIn","values":["front"]}]},"policyTypes":["Ingress","Egress"]}},
			{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicy","metadata":{"name":"bad-operator","namespace":"a"},
				"spec":{"podSelector":{"matchExpressions":[{"key":"app","operator":"Gt","values":["1"]}]},"policyTypes":["Ingress"]}},
			{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicy","metadata":{"name":"all-out","namespace":"a"},
				"spec":{"podSelector":{},"policyTypes":["Egress"]}}]}`))
		got := policyAttrs(byKey(frag, "k8s-workload", "namespace", "kind", "name"))
		want := map[string]map[string]string{
			"a/Deployment/api": p("all-out, front-in", "true", "true"),
			"a/StatefulSet/db": p("all-out, labelled", "true", "true"),
			"a/Pod/tool":       p("all-out, no-dev-out", "true", "true"),
			"b/Deployment/api": p("", "false", "false"),
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("policies on workloads =\n%v\nwant\n%v", got, want)
		}
		mergeInto(t, graph.New(reg), reg, frag)
	})
}
