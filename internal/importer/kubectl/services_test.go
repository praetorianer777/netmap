package kubectl_test

import (
	"reflect"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestKubectlServicesAndIngressesRideOver(t *testing.T) {
	req.Verifies(t, "NETMAP-R120")

	reg := builtin(t)
	keyOf := func(n importer.NodeEntry) string {
		a := attrs(n)
		if n.Node.Type == "k8s-workload" {
			return a["namespace"] + "/" + a["kind"] + "/" + a["name"]
		}
		return a["namespace"] + "/" + a["name"]
	}

	t.Run("fake cluster", func(t *testing.T) {
		frag := importInput(t, readFile(t, fixture))
		svc := func(name, typ, cips, ports string) map[string]string {
			return map[string]string{"cluster": clusterName, "namespace": "shop", "name": name, "service-type": typ, "cluster-ips": cips, "ports": ports}
		}
		wantSvc := map[string]map[string]string{
			"shop/web":     svc("web", "ClusterIP", "10.96.0.50", "80/TCP"),
			"shop/db":      svc("db", "ClusterIP", "10.96.0.60", "5432/TCP"),
			"shop/shop-lb": svc("shop-lb", "LoadBalancer", "10.96.0.70", "443:30443/TCP"),
		}
		wantSvc["shop/shop-lb"]["external-addresses"] = "198.51.100.10"
		if got := byKey(frag, "k8s-service", "namespace", "name"); !reflect.DeepEqual(got, wantSvc) {
			t.Errorf("services =\n%v\nwant\n%v", got, wantSvc)
		}
		wantIng := map[string]map[string]string{"shop/shop": {
			"cluster": clusterName, "namespace": "shop", "name": "shop",
			"hosts": "shop.example.test, www.shop.example.test",
			"paths": "shop.example.test/, shop.example.test/checkout, www.shop.example.test/",
		}}
		if got := byKey(frag, "k8s-ingress", "namespace", "name"); !reflect.DeepEqual(got, wantIng) {
			t.Errorf("ingresses =\n%v\nwant\n%v", got, wantIng)
		}

		got := ridesOver(frag, "k8s-service", keyOf)
		for k, v := range ridesOver(frag, "k8s-ingress", keyOf) {
			got["ingress "+k] = v
		}
		want := map[string][]string{
			"shop/web":          {"k8s-workload shop/Deployment/web"},
			"shop/db":           {"k8s-workload shop/StatefulSet/db"},
			"shop/shop-lb":      {"k8s-workload shop/Deployment/web"},
			"ingress shop/shop": {"k8s-service shop/shop-lb", "k8s-service shop/web"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("rides over\n%v\nwant\n%v", got, want)
		}
		for _, n := range frag.Nodes {
			if (n.Node.Type == "k8s-service" || n.Node.Type == "k8s-ingress") && n.Node.Layer != graph.Overlay {
				t.Errorf("%q on layer %q; want overlay", n.Node.ID, n.Node.Layer)
			}
		}
		mergeInto(t, graph.New(reg), reg, frag)
	})

	t.Run("edge cases", func(t *testing.T) {
		frag := importInput(t, []byte(`{"apiVersion":"v1","kind":"List","items":[
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"a-0","namespace":"a","ownerReferences":[{"kind":"StatefulSet","name":"a","controller":true}]},
				"status":{"phase":"Running","podIP":"10.1.0.1"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"b","namespace":"a"},"status":{"phase":"Running","podIP":"10.1.0.2"}},
			{"apiVersion":"v1","kind":"Pod","metadata":{"name":"job-x","namespace":"a","ownerReferences":[{"kind":"Job","name":"job","controller":true}]},
				"status":{"phase":"Running","podIP":"10.1.0.3"}},
			{"apiVersion":"v1","kind":"Service","metadata":{"name":"headless","namespace":"a"},
				"spec":{"clusterIP":"None","ports":[{"port":53,"protocol":"UDP"},{"port":53}]}},
			{"apiVersion":"v1","kind":"Service","metadata":{"name":"ext","namespace":"a"},"spec":{"type":"ExternalName","externalName":"db.example.test"}},
			{"apiVersion":"v1","kind":"Service","metadata":{"name":"np","namespace":"a"},
				"spec":{"type":"NodePort","clusterIPs":["fd00::10","10.96.1.1"],"externalIPs":["203.0.113.5"],"ports":[{"port":80,"nodePort":30080,"protocol":"TCP"}]},
				"status":{"loadBalancer":{"ingress":[{"hostname":"lb.example.test"}]}}},
			{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSlice","metadata":{"name":"headless-1","namespace":"a","labels":{"kubernetes.io/service-name":"headless"}},
				"endpoints":[{"addresses":["10.1.0.1"]},{"addresses":["10.1.0.2"],"targetRef":{"kind":"Pod","name":"b"}},
					{"addresses":["10.1.0.3"],"targetRef":{"kind":"Pod","name":"job-x","namespace":"a"}},{"addresses":["10.9.9.9"]}]},
			{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSlice","metadata":{"name":"orphan","namespace":"a"},
				"endpoints":[{"addresses":["10.1.0.1"]}]},
			{"apiVersion":"networking.k8s.io/v1","kind":"Ingress","metadata":{"name":"i","namespace":"a"},
				"spec":{"defaultBackend":{"service":{"name":"np"}},"rules":[{"host":"x.example.test"},
					{"http":{"paths":[{"backend":{"service":{"name":"missing"}}},{"path":"/r","backend":{"resource":{"kind":"Bucket","name":"b"}}}]}}]}}]}`))
		base := func(name string) map[string]string {
			return map[string]string{"cluster": clusterName, "namespace": "a", "name": name}
		}
		with := func(m map[string]string, kv ...string) map[string]string {
			for i := 0; i < len(kv); i += 2 {
				m[kv[i]] = kv[i+1]
			}
			return m
		}
		wantSvc := map[string]map[string]string{
			"a/headless": with(base("headless"), "service-type", "ClusterIP", "ports", "53/UDP, 53/TCP"),
			"a/ext":      with(base("ext"), "service-type", "ExternalName", "external-addresses", "db.example.test"),
			"a/np": with(base("np"), "service-type", "NodePort", "cluster-ips", "10.96.1.1, fd00::10",
				"external-addresses", "203.0.113.5, lb.example.test", "ports", "80:30080/TCP"),
		}
		if got := byKey(frag, "k8s-service", "namespace", "name"); !reflect.DeepEqual(got, wantSvc) {
			t.Errorf("services =\n%v\nwant\n%v", got, wantSvc)
		}
		wantIng := map[string]map[string]string{"a/i": with(base("i"), "hosts", "x.example.test", "paths", "/, /r")}
		if got := byKey(frag, "k8s-ingress", "namespace", "name"); !reflect.DeepEqual(got, wantIng) {
			t.Errorf("ingresses =\n%v\nwant\n%v", got, wantIng)
		}
		got := ridesOver(frag, "k8s-service", keyOf)
		for k, v := range ridesOver(frag, "k8s-ingress", keyOf) {
			got["ingress "+k] = v
		}
		want := map[string][]string{
			"a/headless":  {"k8s-workload a/Pod/b", "k8s-workload a/StatefulSet/a"},
			"ingress a/i": {"k8s-service a/np"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("rides over\n%v\nwant\n%v", got, want)
		}
		mergeInto(t, graph.New(reg), reg, frag)
	})
}
