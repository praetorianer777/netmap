package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestScrubKubectlRemovesRealNames(t *testing.T) {
	req.Verifies(t, "NETMAP-R136")
	dst := filepath.Join(t.TempDir(), "out")
	var rep bytes.Buffer
	if err := run("testdata/kubectl", dst, &rep); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, dst)
	if len(got) != 1 {
		t.Fatalf("want one output file, got %d", len(got))
	}
	var name, text string
	for name, text = range got {
	}
	for _, real := range []string{"gitea", "fakeburrow", "homelab", "192.168.50."} {
		if strings.Contains(strings.ToLower(name+"\n"+text), real) {
			t.Errorf("real value %q left in the output", real)
		}
	}

	items := dig(decode(t, text), "items").([]any)
	byKind := map[string][]any{}
	for _, it := range items {
		k := dig(it, "kind").(string)
		byKind[k] = append(byKind[k], it)
	}
	node, deploy, rs, svc, slice, ing := byKind["Node"][0], byKind["Deployment"][0], byKind["ReplicaSet"][0],
		byKind["Service"][0], byKind["EndpointSlice"][0], byKind["Ingress"][0]
	app, dns := byKind["Pod"][0], byKind["Pod"][1]
	str := func(v any, path ...any) string {
		s, _ := dig(v, path...).(string)
		return s
	}

	nodeName := str(node, "metadata", "name")
	for _, v := range []string{
		str(node, "metadata", "labels", "kubernetes.io/hostname"), str(node, "status", "addresses", 1, "address"),
		str(app, "spec", "nodeName"), str(dns, "spec", "nodeName"), str(slice, "endpoints", 0, "nodeName"),
	} {
		if v != nodeName {
			t.Error("node name is not the same in node, label, address, pods and endpoints")
		}
	}
	if str(node, "status", "addresses", 0, "address") != str(app, "status", "hostIP") ||
		str(ing, "status", "loadBalancer", "ingress", 0, "ip") != str(app, "status", "hostIP") {
		t.Error("node address differs between node, pod and ingress status")
	}

	subset := func(sel, labels any) bool {
		sm, _ := sel.(map[string]any)
		lm, _ := labels.(map[string]any)
		for k, v := range sm {
			if lm[k] != v {
				return false
			}
		}
		return len(sm) > 0
	}
	if !subset(dig(deploy, "spec", "selector", "matchLabels"), dig(deploy, "spec", "template", "metadata", "labels")) ||
		!subset(dig(deploy, "spec", "selector", "matchLabels"), dig(app, "metadata", "labels")) ||
		!subset(dig(rs, "spec", "selector", "matchLabels"), dig(app, "metadata", "labels")) ||
		!subset(dig(svc, "spec", "selector"), dig(app, "metadata", "labels")) {
		t.Error("a selector no longer matches the labels it selected")
	}
	if dig(deploy, "spec", "template", "metadata", "labels") == nil ||
		len(dig(app, "metadata", "labels").(map[string]any)) != 4 {
		t.Error("labels lost")
	}
	if str(rs, "metadata", "ownerReferences", 0, "name") != str(deploy, "metadata", "name") ||
		str(app, "metadata", "ownerReferences", 0, "name") != str(rs, "metadata", "name") ||
		str(slice, "endpoints", 0, "targetRef", "name") != str(app, "metadata", "name") {
		t.Error("an owner or target reference no longer names its object")
	}
	if !strings.HasPrefix(str(rs, "metadata", "name"), str(deploy, "metadata", "name")+"-") {
		t.Error("the replica set name no longer starts with its deployment's name")
	}
	if str(ing, "spec", "rules", 0, "http", "paths", 0, "backend", "service", "name") != str(svc, "metadata", "name") ||
		str(slice, "metadata", "labels", "kubernetes.io/service-name") != str(svc, "metadata", "name") {
		t.Error("ingress backend or endpoint slice no longer names its service")
	}
	if str(slice, "endpoints", 0, "addresses", 0) != str(app, "status", "podIP") {
		t.Error("endpoint address differs from the pod address")
	}

	host := str(ing, "spec", "rules", 0, "host")
	_, domain, _ := strings.Cut(host, ".")
	if str(ing, "spec", "tls", 0, "hosts", 0) != host || str(ing, "spec", "tls", 0, "hosts", 1) != "*."+domain {
		t.Error("TLS hosts no longer match the ingress host and its domain")
	}
	if !strings.HasPrefix(str(app, "spec", "containers", 1, "image"), "registry."+domain+"/") {
		t.Error("private registry does not keep its replaced domain")
	}
	if !strings.HasPrefix(str(app, "spec", "containers", 0, "image"), "docker.io/") ||
		str(dns, "spec", "containers", 0, "image") != "registry.k8s.io/coredns/coredns:v1.11.1" {
		t.Error("public registry or generic image changed")
	}
	if str(dns, "metadata", "namespace") != "kube-system" || str(dns, "metadata", "labels", "k8s-app") == "" {
		t.Error("system namespace or label changed")
	}
	if str(app, "metadata", "namespace") != str(svc, "metadata", "namespace") ||
		str(app, "metadata", "namespace") != str(slice, "endpoints", 0, "targetRef", "namespace") {
		t.Error("application namespace not replaced consistently")
	}
	if str(app, "spec", "serviceAccountName") == "" || str(app, "spec", "volumes", 0, "configMap", "name") == "" ||
		str(app, "spec", "containers", 0, "volumeMounts", 0, "mountPath") == "" {
		t.Error("a field was dropped instead of scrubbed")
	}
}
